package vm

import (
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"

	"chainRWA/core/state"
	"chainRWA/core/types"
)

// Ensure StateDBAdapter adheres strictly to Geth's vm.StateDB interface.
var _ vm.StateDB = (*StateDBAdapter)(nil)

// Conversion helpers between ChainRWA types and Geth common types.
func ToCommonAddress(a types.Address) common.Address { return common.Address(a) }
func FromCommonAddress(a common.Address) types.Address { return types.Address(a) }
func ToCommonHash(h types.Hash) common.Hash         { return common.Hash(h) }
func FromCommonHash(h common.Hash) types.Hash       { return types.Hash(h) }

func bigToUint256(b *big.Int) *uint256.Int {
	if b == nil {
		return uint256.NewInt(0)
	}
	u, _ := uint256.FromBig(b)
	return u
}

// snapshotRecord stores boundary markers for state rollback.
type snapshotRecord struct {
	journalIndex int
	logIndex     int
}

// journalEntry is an undo log action.
type journalEntry interface {
	revert(s *StateDBAdapter)
}

type balanceChange struct {
	addr common.Address
	prev *big.Int
}

func (c balanceChange) revert(s *StateDBAdapter) {
	s.underlying.SetBalance(FromCommonAddress(c.addr), c.prev)
}

type nonceChange struct {
	addr common.Address
	prev uint64
}

func (c nonceChange) revert(s *StateDBAdapter) {
	s.underlying.SetNonce(FromCommonAddress(c.addr), c.prev)
}

type storageChange struct {
	addr common.Address
	slot common.Hash
	prev common.Hash
}

func (c storageChange) revert(s *StateDBAdapter) {
	s.underlying.SetState(FromCommonAddress(c.addr), FromCommonHash(c.slot), FromCommonHash(c.prev))
}

type codeChange struct {
	addr common.Address
	prev []byte
}

func (c codeChange) revert(s *StateDBAdapter) {
	s.underlying.SetCode(FromCommonAddress(c.addr), c.prev)
}

type createAccountChange struct {
	addr          common.Address
	existedBefore bool
}

func (c createAccountChange) revert(s *StateDBAdapter) {
	if !c.existedBefore {
		// Reset back to empty
		s.underlying.SetAccount(FromCommonAddress(c.addr), types.NewAccount(0, big.NewInt(0)))
	}
}

type refundChange struct {
	prev uint64
}

func (c refundChange) revert(s *StateDBAdapter) {
	s.refund = c.prev
}

type transientStorageChange struct {
	addr common.Address
	key  common.Hash
	prev common.Hash
}

func (c transientStorageChange) revert(s *StateDBAdapter) {
	if s.transientStorage[c.addr] != nil {
		if c.prev == (common.Hash{}) {
			delete(s.transientStorage[c.addr], c.key)
		} else {
			s.transientStorage[c.addr][c.key] = c.prev
		}
	}
}

type selfDestructChange struct {
	addr common.Address
	prev bool
}

func (c selfDestructChange) revert(s *StateDBAdapter) {
	if !c.prev {
		delete(s.selfDestructed, c.addr)
	} else {
		s.selfDestructed[c.addr] = true
	}
}

// StateDBAdapter bridges our custom core/state.StateDB to Geth's vm.StateDB interface.
type StateDBAdapter struct {
	underlying *state.StateDB
	mu         sync.RWMutex

	refund         uint64
	selfDestructed map[common.Address]bool
	logs           []*gethtypes.Log
	preimages      map[common.Hash][]byte

	// EIP-1153 Transient storage
	transientStorage map[common.Address]map[common.Hash]common.Hash

	// EIP-2929 Access list
	accessListAddrs map[common.Address]bool
	accessListSlots map[common.Address]map[common.Hash]bool

	// Snapshot revision journal stack
	journal   []journalEntry
	snapshots []snapshotRecord
}

// NewStateDBAdapter constructs a StateDBAdapter wrapping our StateDB.
func NewStateDBAdapter(s *state.StateDB) *StateDBAdapter {
	return &StateDBAdapter{
		underlying:       s,
		selfDestructed:   make(map[common.Address]bool),
		logs:             make([]*gethtypes.Log, 0),
		preimages:        make(map[common.Hash][]byte),
		transientStorage: make(map[common.Address]map[common.Hash]common.Hash),
		accessListAddrs:  make(map[common.Address]bool),
		accessListSlots:  make(map[common.Address]map[common.Hash]bool),
		journal:          make([]journalEntry, 0),
		snapshots:        make([]snapshotRecord, 0),
	}
}

// Underlying returns the encapsulated ChainRWA StateDB instance.
func (s *StateDBAdapter) Underlying() *state.StateDB {
	return s.underlying
}

// --- Account Management ---

func (s *StateDBAdapter) CreateAccount(addr common.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	existed := s.underlying.Exist(FromCommonAddress(addr))
	s.journal = append(s.journal, createAccountChange{addr: addr, existedBefore: existed})

	s.underlying.CreateAccount(FromCommonAddress(addr))
}

func (s *StateDBAdapter) Exist(addr common.Address) bool {
	return s.underlying.Exist(FromCommonAddress(addr))
}

func (s *StateDBAdapter) Empty(addr common.Address) bool {
	return s.underlying.Empty(FromCommonAddress(addr))
}

// --- Balance Management ---

func (s *StateDBAdapter) GetBalance(addr common.Address) *uint256.Int {
	bal := s.underlying.GetBalance(FromCommonAddress(addr))
	return bigToUint256(bal)
}

func (s *StateDBAdapter) AddBalance(addr common.Address, amount *uint256.Int) {
	if amount == nil || amount.IsZero() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.underlying.GetBalance(FromCommonAddress(addr))
	s.journal = append(s.journal, balanceChange{addr: addr, prev: prev})

	s.underlying.AddBalance(FromCommonAddress(addr), amount.ToBig())
}

func (s *StateDBAdapter) SubBalance(addr common.Address, amount *uint256.Int) {
	if amount == nil || amount.IsZero() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.underlying.GetBalance(FromCommonAddress(addr))
	s.journal = append(s.journal, balanceChange{addr: addr, prev: prev})

	_ = s.underlying.SubBalance(FromCommonAddress(addr), amount.ToBig())
}

// --- Nonce Management ---

func (s *StateDBAdapter) GetNonce(addr common.Address) uint64 {
	return s.underlying.GetNonce(FromCommonAddress(addr))
}

func (s *StateDBAdapter) SetNonce(addr common.Address, nonce uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.underlying.GetNonce(FromCommonAddress(addr))
	s.journal = append(s.journal, nonceChange{addr: addr, prev: prev})

	s.underlying.SetNonce(FromCommonAddress(addr), nonce)
}

// --- Contract Bytecode & Hash ---

func (s *StateDBAdapter) GetCode(addr common.Address) []byte {
	return s.underlying.GetCode(FromCommonAddress(addr))
}

func (s *StateDBAdapter) SetCode(addr common.Address, code []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.underlying.GetCode(FromCommonAddress(addr))
	s.journal = append(s.journal, codeChange{addr: addr, prev: prev})

	s.underlying.SetCode(FromCommonAddress(addr), code)
}

func (s *StateDBAdapter) GetCodeHash(addr common.Address) common.Hash {
	code := s.underlying.GetCode(FromCommonAddress(addr))
	if len(code) == 0 {
		return crypto.Keccak256Hash(nil)
	}
	return crypto.Keccak256Hash(code)
}

func (s *StateDBAdapter) GetCodeSize(addr common.Address) int {
	return len(s.underlying.GetCode(FromCommonAddress(addr)))
}

// --- Persistent Contract Storage ---

func (s *StateDBAdapter) GetState(addr common.Address, slot common.Hash) common.Hash {
	val := s.underlying.GetState(FromCommonAddress(addr), FromCommonHash(slot))
	return ToCommonHash(val)
}

func (s *StateDBAdapter) SetState(addr common.Address, slot common.Hash, value common.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.GetState(addr, slot)
	s.journal = append(s.journal, storageChange{addr: addr, slot: slot, prev: prev})

	s.underlying.SetState(FromCommonAddress(addr), FromCommonHash(slot), FromCommonHash(value))
}

func (s *StateDBAdapter) GetCommittedState(addr common.Address, slot common.Hash) common.Hash {
	return s.GetState(addr, slot)
}

// --- Transient Storage (EIP-1153) ---

func (s *StateDBAdapter) GetTransientState(addr common.Address, key common.Hash) common.Hash {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if slots, ok := s.transientStorage[addr]; ok {
		return slots[key]
	}
	return common.Hash{}
}

func (s *StateDBAdapter) SetTransientState(addr common.Address, key, value common.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := common.Hash{}
	if slots, ok := s.transientStorage[addr]; ok {
		prev = slots[key]
	} else {
		s.transientStorage[addr] = make(map[common.Hash]common.Hash)
	}

	s.journal = append(s.journal, transientStorageChange{addr: addr, key: key, prev: prev})
	s.transientStorage[addr][key] = value
}

// --- Self-Destruct Mechanics ---

func (s *StateDBAdapter) SelfDestruct(addr common.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.selfDestructed[addr]
	s.journal = append(s.journal, selfDestructChange{addr: addr, prev: prev})
	s.selfDestructed[addr] = true
}

func (s *StateDBAdapter) HasSelfDestructed(addr common.Address) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.selfDestructed[addr]
}

func (s *StateDBAdapter) Selfdestruct6780(addr common.Address) {
	s.SelfDestruct(addr)
}

// --- Gas Refund Mechanics ---

func (s *StateDBAdapter) AddRefund(gas uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.journal = append(s.journal, refundChange{prev: s.refund})
	s.refund += gas
}

func (s *StateDBAdapter) SubRefund(gas uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.journal = append(s.journal, refundChange{prev: s.refund})
	if gas > s.refund {
		s.refund = 0
	} else {
		s.refund -= gas
	}
}

func (s *StateDBAdapter) GetRefund() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.refund
}

// --- EIP-2929 Access List Mechanics ---

func (s *StateDBAdapter) AddressInAccessList(addr common.Address) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.accessListAddrs[addr]
}

func (s *StateDBAdapter) SlotInAccessList(addr common.Address, slot common.Hash) (bool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	addrOk := s.accessListAddrs[addr]
	slotOk := false
	if slots, ok := s.accessListSlots[addr]; ok {
		slotOk = slots[slot]
	}
	return addrOk, slotOk
}

func (s *StateDBAdapter) AddAddressToAccessList(addr common.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accessListAddrs[addr] = true
}

func (s *StateDBAdapter) AddSlotToAccessList(addr common.Address, slot common.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accessListAddrs[addr] = true
	if s.accessListSlots[addr] == nil {
		s.accessListSlots[addr] = make(map[common.Hash]bool)
	}
	s.accessListSlots[addr][slot] = true
}

func (s *StateDBAdapter) Prepare(rules params.Rules, sender, coinbase common.Address, dest *common.Address, precompiles []common.Address, txAccesses gethtypes.AccessList) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.accessListAddrs[sender] = true
	s.accessListAddrs[coinbase] = true
	if dest != nil {
		s.accessListAddrs[*dest] = true
	}
	for _, p := range precompiles {
		s.accessListAddrs[p] = true
	}
	for _, al := range txAccesses {
		s.accessListAddrs[al.Address] = true
		if s.accessListSlots[al.Address] == nil {
			s.accessListSlots[al.Address] = make(map[common.Hash]bool)
		}
		for _, slot := range al.StorageKeys {
			s.accessListSlots[al.Address][slot] = true
		}
	}
}

// --- Snapshots & Revert Stack ---

func (s *StateDBAdapter) Snapshot() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := len(s.snapshots)
	s.snapshots = append(s.snapshots, snapshotRecord{
		journalIndex: len(s.journal),
		logIndex:     len(s.logs),
	})
	return id
}

func (s *StateDBAdapter) RevertToSnapshot(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id < 0 || id >= len(s.snapshots) {
		return
	}

	snap := s.snapshots[id]

	// Roll back journal in reverse
	for i := len(s.journal) - 1; i >= snap.journalIndex; i-- {
		s.journal[i].revert(s)
	}

	s.journal = s.journal[:snap.journalIndex]
	s.snapshots = s.snapshots[:id]

	if snap.logIndex < len(s.logs) {
		s.logs = s.logs[:snap.logIndex]
	}
}

// --- Logs and Preimages ---

func (s *StateDBAdapter) AddLog(log *gethtypes.Log) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, log)
}

func (s *StateDBAdapter) Logs() []*gethtypes.Log {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*gethtypes.Log, len(s.logs))
	copy(out, s.logs)
	return out
}

func (s *StateDBAdapter) AddPreimage(hash common.Hash, preimage []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.preimages[hash] = common.CopyBytes(preimage)
}
