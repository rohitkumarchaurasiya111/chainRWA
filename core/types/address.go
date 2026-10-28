package types

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	// AddressLength is the expected length of an EVM address in bytes.
	AddressLength = 20
)

// Address represents a 20-byte EVM-compatible account or contract address.
type Address [AddressLength]byte

// ZeroAddress represents an empty or uninitialized 20-byte address.
var ZeroAddress = Address{}

// Hex returns the EIP-55 style / standard lowercase hex string representation with 0x prefix.
func (a Address) Hex() string {
	return "0x" + hex.EncodeToString(a[:])
}

// String implements the fmt.Stringer interface.
func (a Address) String() string {
	return a.Hex()
}

// Bytes returns the raw byte slice of the address.
func (a Address) Bytes() []byte {
	return a[:]
}

// IsZero returns true if the address is the zero address.
func (a Address) IsZero() bool {
	return a == ZeroAddress
}

// BytesToAddress converts an arbitrary byte slice to an Address.
// If the slice is longer than 20 bytes, it takes the trailing 20 bytes (EVM convention).
// If shorter, it left-pads with zeros.
func BytesToAddress(b []byte) Address {
	var a Address
	if len(b) > AddressLength {
		b = b[len(b)-AddressLength:]
	}
	copy(a[AddressLength-len(b):], b)
	return a
}

// HexToAddress parses a hex string (with or without 0x prefix) into an Address.
// Returns an error if the hex string is malformed or not exactly 20 bytes (40 hex characters).
func HexToAddress(s string) (Address, error) {
	clean := strings.TrimPrefix(s, "0x")
	clean = strings.TrimPrefix(clean, "0X")

	if len(clean) != AddressLength*2 {
		return Address{}, fmt.Errorf("invalid address length: expected %d hex chars, got %d", AddressLength*2, len(clean))
	}

	bytes, err := hex.DecodeString(clean)
	if err != nil {
		return Address{}, fmt.Errorf("invalid hex encoding: %w", err)
	}

	var a Address
	copy(a[:], bytes)
	return a, nil
}

// MustHexToAddress parses a hex address string and panics if invalid.
// Useful for hardcoded system addresses and tests.
func MustHexToAddress(s string) Address {
	addr, err := HexToAddress(s)
	if err != nil {
		panic(err)
	}
	return addr
}

// IsValidAddress checks whether the provided string is a syntactically valid 20-byte hex address.
func IsValidAddress(s string) bool {
	clean := strings.TrimPrefix(s, "0x")
	clean = strings.TrimPrefix(clean, "0X")

	if len(clean) != AddressLength*2 {
		return false
	}
	for _, c := range []byte(clean) {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// Validate ensures the address is not empty/zero if required by business logic.
func (a Address) Validate() error {
	if a.IsZero() {
		return errors.New("address cannot be zero")
	}
	return nil
}

// CreateAddress computes the Ethereum contract address created by sender with a given nonce.
func CreateAddress(sender Address, nonce uint64) Address {
	cAddr := crypto.CreateAddress(common.Address(sender), nonce)
	return Address(cAddr)
}

