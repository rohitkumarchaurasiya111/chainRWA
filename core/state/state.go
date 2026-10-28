package state

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"sync"

	"chainRWA/core/storage"
	"chainRWA/core/types"
)

// stateObject represents an active in-memory cached account entry undergoing state transitions.
type stateObject struct {
	address types.Address
	account *types.Account
	dirty   bool
	created bool
}

// StateDB manages the world state of accounts, balances, and contracts on top of the authenticated Trie.
type StateDB struct {
	store storage.KeyValueStore
	trie  *Trie

	mu           sync.RWMutex
	stateObjects map[types.Address]*stateObject

	// Contract storage slots: addr -> slot -> value
	storageCache map[types.Address]map[types.Hash]types.Hash
	storageDirty map[types.Address]map[types.Hash]bool

	// Contract bytecode: addr -> bytecode
	codeCache map[types.Address][]byte
	codeDirty map[types.Address]bool
}

// New creates a new StateDB initialized to the provided state root hash.
func New(root types.Hash, store storage.KeyValueStore) (*StateDB, error) {
	tr, err := NewTrie(root, store)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize state trie: %w", err)
	}

	return &StateDB{
		store:        store,
		trie:         tr,
		stateObjects: make(map[types.Address]*stateObject),
		storageCache: make(map[types.Address]map[types.Hash]types.Hash),
		storageDirty: make(map[types.Address]map[types.Hash]bool),
		codeCache:    make(map[types.Address][]byte),
		codeDirty:    make(map[types.Address]bool),
	}, nil
}

// Store returns the backing KeyValueStore.
func (s *StateDB) Store() storage.KeyValueStore {
	return s.store
}

// Trie returns the underlying authenticated state trie.
func (s *StateDB) Trie() *Trie {
	return s.trie
}

func contractStorageKey(addr types.Address, slot types.Hash) []byte {
	k := make([]byte, 3+types.AddressLength+32)
	copy(k[0:3], "st:")
	copy(k[3:3+types.AddressLength], addr.Bytes())
	copy(k[3+types.AddressLength:], slot.Bytes())
	return k
}

func contractCodeKey(addr types.Address) []byte {
	k := make([]byte, 3+types.AddressLength)
	copy(k[0:3], "cd:")
	copy(k[3:], addr.Bytes())
	return k
}

// getOrCreateStateObject retrieves the account from the in-memory cache or fetches it from the trie.
func (s *StateDB) getOrCreateStateObject(addr types.Address) (*stateObject, error) {
	if obj, ok := s.stateObjects[addr]; ok {
		return obj, nil
	}

	// Try reading from trie
	data, err := s.trie.Get(addr.Bytes())
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			// Account does not exist yet; initialize empty account
			acc := types.NewAccount(0, big.NewInt(0))
			obj := &stateObject{
				address: addr,
				account: acc,
				dirty:   false,
				created: false,
			}
			s.stateObjects[addr] = obj
			return obj, nil
		}
		return nil, fmt.Errorf("failed to fetch account from trie: %w", err)
	}

	acc, err := types.DecodeAccount(data)
	if err != nil {
		return nil, fmt.Errorf("corrupted account data for %s: %w", addr.Hex(), err)
	}

	obj := &stateObject{
		address: addr,
		account: acc,
		dirty:   false,
		created: true,
	}
	s.stateObjects[addr] = obj
	return obj, nil
}

// CreateAccount explicitly registers a new account at addr.
func (s *StateDB) CreateAccount(addr types.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stateObjects[addr] = &stateObject{
		address: addr,
		account: types.NewAccount(0, big.NewInt(0)),
		dirty:   true,
		created: true,
	}
}

// Exist reports whether the given account exists in state.
func (s *StateDB) Exist(addr types.Address) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if obj, ok := s.stateObjects[addr]; ok {
		return obj.created || !obj.account.IsEmpty()
	}
	data, err := s.trie.Get(addr.Bytes())
	return err == nil && len(data) > 0
}

// Empty reports whether the account is empty (nonce == 0, balance == 0, code == empty).
func (s *StateDB) Empty(addr types.Address) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return true
	}
	return obj.account.IsEmpty()
}

// GetAccount returns a copy of the Account for the given address.
func (s *StateDB) GetAccount(addr types.Address) (*types.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return nil, err
	}
	return obj.account.Copy(), nil
}

// SetAccount overwrites the account state for the given address and marks it dirty.
func (s *StateDB) SetAccount(addr types.Address, acc *types.Account) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stateObjects[addr] = &stateObject{
		address: addr,
		account: acc.Copy(),
		dirty:   true,
		created: true,
	}
}

// GetBalance returns the balance of an address (0 if unallocated).
func (s *StateDB) GetBalance(addr types.Address) *big.Int {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil || obj.account.Balance == nil {
		return big.NewInt(0)
	}
	return new(big.Int).Set(obj.account.Balance)
}

// SetBalance updates the account balance and marks it dirty.
func (s *StateDB) SetBalance(addr types.Address, amount *big.Int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return
	}
	if obj.account.Balance == nil {
		obj.account.Balance = new(big.Int)
	}
	if amount != nil {
		obj.account.Balance.Set(amount)
	} else {
		obj.account.Balance.SetUint64(0)
	}
	obj.dirty = true
}

// AddBalance adds amount to an account's balance.
func (s *StateDB) AddBalance(addr types.Address, amount *big.Int) {
	if amount == nil || amount.Sign() == 0 {
		return
	}
	current := s.GetBalance(addr)
	s.SetBalance(addr, new(big.Int).Add(current, amount))
}

// SubBalance subtracts amount from an account's balance. Returns error on insufficient balance.
func (s *StateDB) SubBalance(addr types.Address, amount *big.Int) error {
	if amount == nil || amount.Sign() == 0 {
		return nil
	}
	current := s.GetBalance(addr)
	if current.Cmp(amount) < 0 {
		return fmt.Errorf("insufficient balance for %s: has %s, deducting %s", addr.Hex(), current.String(), amount.String())
	}
	s.SetBalance(addr, new(big.Int).Sub(current, amount))
	return nil
}

// GetNonce returns the transaction nonce of the given address.
func (s *StateDB) GetNonce(addr types.Address) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return 0
	}
	return obj.account.Nonce
}

// SetNonce updates the nonce for the given address.
func (s *StateDB) SetNonce(addr types.Address, nonce uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return
	}
	obj.account.Nonce = nonce
	obj.dirty = true
}

// GetCodeHash returns the code hash of the account (EmptyCodeHash if EOA).
func (s *StateDB) GetCodeHash(addr types.Address) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil || len(obj.account.CodeHash) == 0 {
		return types.EmptyCodeHash[:]
	}
	res := make([]byte, len(obj.account.CodeHash))
	copy(res, obj.account.CodeHash)
	return res
}

// SetCodeHash updates the bytecode digest for a deployed contract account.
func (s *StateDB) SetCodeHash(addr types.Address, codeHash []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return
	}
	ch := make([]byte, len(codeHash))
	copy(ch, codeHash)
	obj.account.CodeHash = ch
	obj.dirty = true
}

// GetCode retrieves the runtime bytecode of a contract.
func (s *StateDB) GetCode(addr types.Address) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	if code, ok := s.codeCache[addr]; ok {
		c := make([]byte, len(code))
		copy(c, code)
		return c
	}

	key := contractCodeKey(addr)
	code, err := s.trie.Get(key)
	if err != nil {
		return nil
	}
	if s.codeCache[addr] == nil {
		s.codeCache[addr] = code
	}
	c := make([]byte, len(code))
	copy(c, code)
	return c
}

// SetCode sets the runtime bytecode and updates the code hash of the contract.
func (s *StateDB) SetCode(addr types.Address, code []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()

	codeCopy := make([]byte, len(code))
	copy(codeCopy, code)
	s.codeCache[addr] = codeCopy
	s.codeDirty[addr] = true

	obj, err := s.getOrCreateStateObject(addr)
	if err != nil {
		return
	}
	if len(code) > 0 {
		h := sha256.Sum256(code)
		obj.account.CodeHash = h[:]
	} else {
		obj.account.CodeHash = types.EmptyCodeHash[:]
	}
	obj.dirty = true
}

// GetState retrieves a 32-byte storage slot value from the contract's storage trie.
func (s *StateDB) GetState(addr types.Address, slot types.Hash) types.Hash {
	s.mu.Lock()
	defer s.mu.Unlock()

	if slots, ok := s.storageCache[addr]; ok {
		if val, ok := slots[slot]; ok {
			return val
		}
	}

	key := contractStorageKey(addr, slot)
	data, err := s.trie.Get(key)
	if err != nil {
		return types.ZeroHash
	}
	val := types.BytesToHash(data)

	if s.storageCache[addr] == nil {
		s.storageCache[addr] = make(map[types.Hash]types.Hash)
	}
	s.storageCache[addr][slot] = val
	return val
}

// SetState modifies a contract's storage slot and marks it dirty.
func (s *StateDB) SetState(addr types.Address, slot types.Hash, value types.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.storageCache[addr] == nil {
		s.storageCache[addr] = make(map[types.Hash]types.Hash)
	}
	if s.storageDirty[addr] == nil {
		s.storageDirty[addr] = make(map[types.Hash]bool)
	}

	s.storageCache[addr][slot] = value
	s.storageDirty[addr][slot] = true

	// Mark owning account dirty
	if obj, err := s.getOrCreateStateObject(addr); err == nil {
		obj.dirty = true
	}
}

// IntermediateRoot writes all in-memory modified accounts, code, and storage into the trie and computes the root hash.
func (s *StateDB) IntermediateRoot() types.Hash {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 1. Flush dirty contract code
	for addr, isDirty := range s.codeDirty {
		if !isDirty {
			continue
		}
		code := s.codeCache[addr]
		key := contractCodeKey(addr)
		if len(code) == 0 {
			_ = s.trie.Delete(key)
		} else {
			_ = s.trie.Update(key, code)
		}
		s.codeDirty[addr] = false
	}

	// 2. Flush dirty contract storage slots
	for addr, slots := range s.storageDirty {
		for slot, isDirty := range slots {
			if !isDirty {
				continue
			}
			val := s.storageCache[addr][slot]
			key := contractStorageKey(addr, slot)
			if val.IsZero() {
				_ = s.trie.Delete(key)
			} else {
				_ = s.trie.Update(key, val[:])
			}
			s.storageDirty[addr][slot] = false
		}
	}

	// 3. Flush dirty account objects
	for addr, obj := range s.stateObjects {
		if !obj.dirty {
			continue
		}

		if obj.account.IsEmpty() && !obj.created {
			_ = s.trie.Delete(addr.Bytes())
		} else {
			encoded, err := obj.account.Encode()
			if err != nil {
				continue
			}
			_ = s.trie.Update(addr.Bytes(), encoded)
		}
		obj.dirty = false
	}

	return s.trie.Hash()
}

// Commit flushes all dirty state objects to the trie and writes all dirty trie nodes to disk.
func (s *StateDB) Commit() (types.Hash, error) {
	root := s.IntermediateRoot()

	if s.store != nil {
		if err := s.trie.Commit(s.store); err != nil {
			return types.ZeroHash, fmt.Errorf("failed to commit trie to storage: %w", err)
		}
	}

	return root, nil
}
