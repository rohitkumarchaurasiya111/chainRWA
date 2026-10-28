package types

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
)

// EmptyCodeHash represents the SHA-256 hash of an empty byte slice.
var EmptyCodeHash = sha256.Sum256([]byte{})

// Account represents the persistent on-chain state of an EVM/ChainRWA account or smart contract.
type Account struct {
	Nonce       uint64 `json:"nonce"`
	Balance     *big.Int `json:"balance"`
	StorageRoot Hash     `json:"storageRoot"` // 32-byte root hash of contract storage trie
	CodeHash    []byte   `json:"codeHash"`    // 32-byte hash of contract bytecode (EmptyCodeHash if EOA)
}

// NewAccount creates an initialized Account instance with safe defaults.
func NewAccount(nonce uint64, balance *big.Int) *Account {
	bal := new(big.Int)
	if balance != nil {
		bal.Set(balance)
	}
	codeHashCopy := make([]byte, len(EmptyCodeHash))
	copy(codeHashCopy, EmptyCodeHash[:])

	return &Account{
		Nonce:       nonce,
		Balance:     bal,
		StorageRoot: ZeroHash,
		CodeHash:    codeHashCopy,
	}
}

// Copy performs a deep copy of the Account.
func (acc *Account) Copy() *Account {
	bal := new(big.Int)
	if acc.Balance != nil {
		bal.Set(acc.Balance)
	}
	codeHashCopy := make([]byte, len(acc.CodeHash))
	copy(codeHashCopy, acc.CodeHash)

	return &Account{
		Nonce:       acc.Nonce,
		Balance:     bal,
		StorageRoot: acc.StorageRoot,
		CodeHash:    codeHashCopy,
	}
}

// IsEmpty returns true if the account contains no balance, zero nonce, and no code.
func (acc *Account) IsEmpty() bool {
	hasBalance := acc.Balance != nil && acc.Balance.Sign() != 0
	hasCode := len(acc.CodeHash) > 0 && !bytes.Equal(acc.CodeHash, EmptyCodeHash[:])
	hasStorage := !acc.StorageRoot.IsZero()
	return acc.Nonce == 0 && !hasBalance && !hasCode && !hasStorage
}

// Encode serializes the Account into a deterministic, canonical binary representation.
// Layout:
// [8 bytes: Nonce]
// [2 bytes: Balance length] + [Balance big-endian bytes]
// [32 bytes: StorageRoot]
// [2 bytes: CodeHash length] + [CodeHash bytes]
func (acc *Account) Encode() ([]byte, error) {
	buf := new(bytes.Buffer)

	// 1. Nonce (8 bytes big-endian)
	var nonceBuf [8]byte
	binary.BigEndian.PutUint64(nonceBuf[:], acc.Nonce)
	buf.Write(nonceBuf[:])

	// 2. Balance (2-byte length prefix + big.Int bytes)
	var balBytes []byte
	if acc.Balance != nil && acc.Balance.Sign() != 0 {
		balBytes = acc.Balance.Bytes()
	}
	if len(balBytes) > 65535 {
		return nil, errors.New("balance byte length exceeds 16-bit prefix limit")
	}
	var balLen [2]byte
	binary.BigEndian.PutUint16(balLen[:], uint16(len(balBytes)))
	buf.Write(balLen[:])
	buf.Write(balBytes)

	// 3. StorageRoot (32 bytes)
	buf.Write(acc.StorageRoot[:])

	// 4. CodeHash (2-byte length prefix + raw bytes)
	if len(acc.CodeHash) > 65535 {
		return nil, errors.New("codeHash byte length exceeds 16-bit prefix limit")
	}
	var codeLen [2]byte
	binary.BigEndian.PutUint16(codeLen[:], uint16(len(acc.CodeHash)))
	buf.Write(codeLen[:])
	buf.Write(acc.CodeHash)

	return buf.Bytes(), nil
}

// DecodeAccount deserializes binary data into an Account struct.
func DecodeAccount(data []byte) (*Account, error) {
	if len(data) < 8+2+32+2 {
		return nil, fmt.Errorf("account binary payload too short: %d bytes", len(data))
	}

	reader := bytes.NewReader(data)

	// 1. Nonce
	var nonce uint64
	if err := binary.Read(reader, binary.BigEndian, &nonce); err != nil {
		return nil, fmt.Errorf("failed to read nonce: %w", err)
	}

	// 2. Balance length & bytes
	var balLen uint16
	if err := binary.Read(reader, binary.BigEndian, &balLen); err != nil {
		return nil, fmt.Errorf("failed to read balance length: %w", err)
	}
	balBytes := make([]byte, balLen)
	if balLen > 0 {
		if _, err := reader.Read(balBytes); err != nil {
			return nil, fmt.Errorf("failed to read balance bytes: %w", err)
		}
	}
	balance := new(big.Int).SetBytes(balBytes)

	// 3. StorageRoot
	var storageRoot Hash
	if _, err := reader.Read(storageRoot[:]); err != nil {
		return nil, fmt.Errorf("failed to read storageRoot: %w", err)
	}

	// 4. CodeHash length & bytes
	var codeLen uint16
	if err := binary.Read(reader, binary.BigEndian, &codeLen); err != nil {
		return nil, fmt.Errorf("failed to read codeHash length: %w", err)
	}
	codeHash := make([]byte, codeLen)
	if codeLen > 0 {
		if _, err := reader.Read(codeHash); err != nil {
			return nil, fmt.Errorf("failed to read codeHash bytes: %w", err)
		}
	}

	return &Account{
		Nonce:       nonce,
		Balance:     balance,
		StorageRoot: storageRoot,
		CodeHash:    codeHash,
	}, nil
}
