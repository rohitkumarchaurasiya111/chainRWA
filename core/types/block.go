package types

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

// Hash represents a 32-byte cryptographic digest (SHA-256).
type Hash [32]byte

// ZeroHash is a 32-byte zeroed hash.
var ZeroHash = Hash{}

// Hex returns the hex-encoded string prefixed with 0x.
func (h Hash) Hex() string {
	return "0x" + hex.EncodeToString(h[:])
}

// String implements the fmt.Stringer interface.
func (h Hash) String() string {
	return h.Hex()
}

// Bytes returns a slice of the hash's bytes.
func (h Hash) Bytes() []byte {
	return h[:]
}

// IsZero returns true if the hash is uninitialized or all zeroes.
func (h Hash) IsZero() bool {
	return h == ZeroHash
}

// BytesToHash converts a byte slice to a 32-byte Hash.
func BytesToHash(b []byte) Hash {
	var h Hash
	if len(b) > 32 {
		b = b[len(b)-32:]
	}
	copy(h[32-len(b):], b)
	return h
}

// HexToHash parses a hex string into a 32-byte Hash.
func HexToHash(s string) (Hash, error) {
	if len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X") {
		s = s[2:]
	}
	if len(s) != 64 {
		return Hash{}, fmt.Errorf("invalid hash length: expected 64 hex characters, got %d", len(s))
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return Hash{}, fmt.Errorf("invalid hex hash: %w", err)
	}
	var h Hash
	copy(h[:], b)
	return h, nil
}

// Header represents the metadata commitment of a block in ChainRWA.
type Header struct {
	ParentHash Hash   `json:"parentHash"`
	Number     uint64 `json:"number"`
	Timestamp  uint64 `json:"timestamp"`
	StateRoot  Hash   `json:"stateRoot"` // Commitment to the global world state
	TxRoot     Hash   `json:"txRoot"`    // Merkle root commitment to included transactions
}

// Block binds the header with the ordered list of transactions.
type Block struct {
	Header       *Header        `json:"header"`
	Transactions []*Transaction `json:"transactions"`
}

// Hash calculates the deterministic cryptographic identifier (digest) of the block header.
// It serializes the 112-byte fixed header representation in big-endian byte order:
// - ParentHash (32 bytes)
// - Number (8 bytes, uint64 big-endian)
// - Timestamp (8 bytes, uint64 big-endian)
// - StateRoot (32 bytes)
// - TxRoot (32 bytes)
func (h *Header) Hash() Hash {
	var buf [112]byte
	copy(buf[0:32], h.ParentHash[:])
	binary.BigEndian.PutUint64(buf[32:40], h.Number)
	binary.BigEndian.PutUint64(buf[40:48], h.Timestamp)
	copy(buf[48:80], h.StateRoot[:])
	copy(buf[80:112], h.TxRoot[:])

	return sha256.Sum256(buf[:])
}

// Hash returns the header hash for the block.
func (b *Block) Hash() Hash {
	return b.Header.Hash()
}

// ComputeTxRoot computes the Merkle root commitment for a slice of transactions.
// If the slice is empty, it returns a 32-byte zero Hash.
// For non-empty slices, it builds a deterministic binary Merkle tree of transaction signing hashes.
func ComputeTxRoot(txs []*Transaction) Hash {
	if len(txs) == 0 {
		return ZeroHash
	}

	leaves := make([]Hash, len(txs))
	for i, tx := range txs {
		leaves[i] = Hash(tx.SigningHash())
	}

	for len(leaves) > 1 {
		// If odd number of leaves, duplicate the last element to complete the pair
		if len(leaves)%2 == 1 {
			leaves = append(leaves, leaves[len(leaves)-1])
		}

		var nextLevel []Hash
		for i := 0; i < len(leaves); i += 2 {
			var combined [64]byte
			copy(combined[0:32], leaves[i][:])
			copy(combined[32:64], leaves[i+1][:])
			nextLevel = append(nextLevel, sha256.Sum256(combined[:]))
		}
		leaves = nextLevel
	}

	return leaves[0]
}

// NewBlock constructs a block and computes its transaction commitment root.
func NewBlock(parentHash Hash, number uint64, timestamp uint64, stateRoot Hash, txs []*Transaction) *Block {
	txList := make([]*Transaction, len(txs))
	copy(txList, txs)

	header := &Header{
		ParentHash: parentHash,
		Number:     number,
		Timestamp:  timestamp,
		StateRoot:  stateRoot,
		TxRoot:     ComputeTxRoot(txList),
	}

	return &Block{
		Header:       header,
		Transactions: txList,
	}
}

// GenesisTimestamp is the fixed deterministic unix timestamp for the genesis block across all nodes.
// Set to 1700000000 (Wed Nov 14 2023 22:13:20 GMT).
const GenesisTimestamp uint64 = 1700000000

// GenesisBlock returns the hardcoded initial block of the ChainRWA ledger.
// It has height 0, empty ParentHash, fixed timestamp, and zero transaction commitment.
func GenesisBlock() *Block {
	header := &Header{
		ParentHash: ZeroHash,
		Number:     0,
		Timestamp:  GenesisTimestamp,
		StateRoot:  ZeroHash,
		TxRoot:     ZeroHash,
	}
	return &Block{
		Header:       header,
		Transactions: []*Transaction{},
	}
}

// VerifyIntegrity checks internal cryptographic consistency:
// 1. Transaction root in header matches computed root of transactions.
// 2. Block height consistency for genesis vs standard blocks.
func (b *Block) VerifyIntegrity() error {
	if b.Header == nil {
		return errors.New("block header is nil")
	}

	computedTxRoot := ComputeTxRoot(b.Transactions)
	if b.Header.TxRoot != computedTxRoot {
		return fmt.Errorf("transaction root mismatch: header has %s, computed %s", b.Header.TxRoot.Hex(), computedTxRoot.Hex())
	}

	if b.Header.Number == 0 {
		if !b.Header.ParentHash.IsZero() {
			return errors.New("genesis block must have zero parent hash")
		}
	} else {
		if b.Header.ParentHash.IsZero() {
			return errors.New("non-genesis block cannot have zero parent hash")
		}
	}

	return nil
}