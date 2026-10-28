package types

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/crypto"
)

// Transaction represents an atomic state transition on ChainRWA (transfer, contract call, or deployment).
type Transaction struct {
	Nonce    uint64   `json:"nonce"`
	To       *Address `json:"to"` // nil indicates contract deployment
	Value    *big.Int `json:"value"`
	GasLimit uint64   `json:"gasLimit"`
	GasPrice *big.Int `json:"gasPrice"`
	Data     []byte   `json:"data"` // EVM bytecode for deployment or ABI call payload

	// Cryptographic signature components (ECDSA secp256k1)
	V *big.Int `json:"v,omitempty"`
	R *big.Int `json:"r,omitempty"`
	S *big.Int `json:"s,omitempty"`
}

// NewTransaction creates a new standard transaction targeting an existing address.
func NewTransaction(nonce uint64, to Address, value *big.Int, gasLimit uint64, gasPrice *big.Int, data []byte) *Transaction {
	val := new(big.Int)
	if value != nil {
		val.Set(value)
	}
	gp := new(big.Int)
	if gasPrice != nil {
		gp.Set(gasPrice)
	}
	dataCopy := make([]byte, len(data))
	copy(dataCopy, data)

	return &Transaction{
		Nonce:    nonce,
		To:       &to,
		Value:    val,
		GasLimit: gasLimit,
		GasPrice: gp,
		Data:     dataCopy,
	}
}

// NewContractCreation creates a contract deployment transaction where To is nil.
func NewContractCreation(nonce uint64, value *big.Int, gasLimit uint64, gasPrice *big.Int, data []byte) *Transaction {
	val := new(big.Int)
	if value != nil {
		val.Set(value)
	}
	gp := new(big.Int)
	if gasPrice != nil {
		gp.Set(gasPrice)
	}
	dataCopy := make([]byte, len(data))
	copy(dataCopy, data)

	return &Transaction{
		Nonce:    nonce,
		To:       nil,
		Value:    val,
		GasLimit: gasLimit,
		GasPrice: gp,
		Data:     dataCopy,
	}
}

// IsContractCreation returns true if the transaction deploys a new contract.
func (tx *Transaction) IsContractCreation() bool {
	return tx.To == nil
}

// Cost returns the maximum funds required to execute the transaction: (GasLimit * GasPrice) + Value.
func (tx *Transaction) Cost() *big.Int {
	gasLimitBig := new(big.Int).SetUint64(tx.GasLimit)
	gp := new(big.Int)
	if tx.GasPrice != nil {
		gp.Set(tx.GasPrice)
	}
	gasCost := new(big.Int).Mul(gasLimitBig, gp)
	if tx.Value != nil {
		return new(big.Int).Add(gasCost, tx.Value)
	}
	return gasCost
}

// SigningHash generates a deterministic SHA-256 cryptographic digest of the transaction fields
// excluding the signature components (V, R, S).
// It applies a canonical, length-prefixed binary serialization to prevent delimiter collisions.
func (tx *Transaction) SigningHash() [32]byte {
	buf := new(bytes.Buffer)

	// 1. Nonce (8 bytes big-endian)
	var nonceBytes [8]byte
	binary.BigEndian.PutUint64(nonceBytes[:], tx.Nonce)
	buf.Write(nonceBytes[:])

	// 2. To Address (1 byte flag + 20 bytes if present, or 0x00 if nil)
	if tx.To != nil {
		buf.WriteByte(0x01)
		buf.Write(tx.To[:])
	} else {
		buf.WriteByte(0x00)
	}

	// 3. Value (length-prefixed big-endian bytes)
	writeBigIntPrefixed(buf, tx.Value)

	// 4. GasLimit (8 bytes big-endian)
	var gasLimitBytes [8]byte
	binary.BigEndian.PutUint64(gasLimitBytes[:], tx.GasLimit)
	buf.Write(gasLimitBytes[:])

	// 5. GasPrice (length-prefixed big-endian bytes)
	writeBigIntPrefixed(buf, tx.GasPrice)

	// 6. Data payload (4-byte length prefix + raw bytes)
	var dataLen [4]byte
	binary.BigEndian.PutUint32(dataLen[:], uint32(len(tx.Data)))
	buf.Write(dataLen[:])
	buf.Write(tx.Data)

	return sha256.Sum256(buf.Bytes())
}

// Sign signs the transaction using an ECDSA secp256k1 private key and populates V, R, S.
func (tx *Transaction) Sign(prv *ecdsa.PrivateKey) error {
	if prv == nil {
		return errors.New("private key cannot be nil")
	}
	h := tx.SigningHash()
	sig, err := crypto.Sign(h[:], prv)
	if err != nil {
		return fmt.Errorf("failed to sign transaction: %w", err)
	}
	tx.R = new(big.Int).SetBytes(sig[0:32])
	tx.S = new(big.Int).SetBytes(sig[32:64])
	tx.V = new(big.Int).SetUint64(uint64(sig[64]))
	return nil
}

// Sender recovers the 20-byte EVM Address of the signing account using ECDSA ecrecover.
func (tx *Transaction) Sender() (Address, error) {
	if tx.V == nil || tx.R == nil || tx.S == nil {
		return ZeroAddress, errors.New("transaction is unsigned (missing signature components)")
	}
	hash := tx.SigningHash()

	rBytes := tx.R.Bytes()
	sBytes := tx.S.Bytes()
	if len(rBytes) > 32 || len(sBytes) > 32 {
		return ZeroAddress, errors.New("invalid signature component length: R or S exceeds 32 bytes")
	}

	var sig [65]byte
	copy(sig[32-len(rBytes):32], rBytes)
	copy(sig[64-len(sBytes):64], sBytes)

	vVal := tx.V.Uint64()
	if vVal >= 35 {
		vVal = (vVal - 35) % 2
	} else if vVal >= 27 {
		vVal = vVal - 27
	}
	if vVal > 1 {
		return ZeroAddress, fmt.Errorf("invalid signature recovery identifier V: %d", tx.V.Uint64())
	}
	sig[64] = byte(vVal)

	pubKeyBytes, err := crypto.Ecrecover(hash[:], sig[:])
	if err != nil {
		return ZeroAddress, fmt.Errorf("cryptographic ecrecover failed: %w", err)
	}

	pubKey, err := crypto.UnmarshalPubkey(pubKeyBytes)
	if err != nil {
		return ZeroAddress, fmt.Errorf("failed to unmarshal recovered public key: %w", err)
	}

	addr := crypto.PubkeyToAddress(*pubKey)
	return Address(addr), nil
}

// Hash returns the unique 32-byte hash identifier of the complete signed transaction.
func (tx *Transaction) Hash() Hash {
	data, _ := tx.Encode()
	return sha256.Sum256(data)
}

// Encode serializes the complete transaction including its signature components.
func (tx *Transaction) Encode() ([]byte, error) {
	buf := new(bytes.Buffer)

	// 1. Base payload
	var nonceBytes [8]byte
	binary.BigEndian.PutUint64(nonceBytes[:], tx.Nonce)
	buf.Write(nonceBytes[:])

	if tx.To != nil {
		buf.WriteByte(0x01)
		buf.Write(tx.To[:])
	} else {
		buf.WriteByte(0x00)
	}

	writeBigIntPrefixed(buf, tx.Value)

	var gasLimitBytes [8]byte
	binary.BigEndian.PutUint64(gasLimitBytes[:], tx.GasLimit)
	buf.Write(gasLimitBytes[:])

	writeBigIntPrefixed(buf, tx.GasPrice)

	var dataLen [4]byte
	binary.BigEndian.PutUint32(dataLen[:], uint32(len(tx.Data)))
	buf.Write(dataLen[:])
	buf.Write(tx.Data)

	// 2. Signature components (V, R, S)
	writeBigIntPrefixed(buf, tx.V)
	writeBigIntPrefixed(buf, tx.R)
	writeBigIntPrefixed(buf, tx.S)

	return buf.Bytes(), nil
}

// DecodeTransaction deserializes binary data into a Transaction.
func DecodeTransaction(data []byte) (*Transaction, error) {
	if len(data) < 8+1+2+8+2+4+2+2+2 {
		return nil, fmt.Errorf("transaction binary payload too short: %d bytes", len(data))
	}
	reader := bytes.NewReader(data)

	// 1. Nonce
	var nonce uint64
	if err := binary.Read(reader, binary.BigEndian, &nonce); err != nil {
		return nil, err
	}

	// 2. To Address
	toFlag, err := reader.ReadByte()
	if err != nil {
		return nil, err
	}
	var toAddr *Address
	if toFlag == 0x01 {
		var addr Address
		if _, err := reader.Read(addr[:]); err != nil {
			return nil, err
		}
		toAddr = &addr
	}

	// 3. Value
	value, err := readBigIntPrefixed(reader)
	if err != nil {
		return nil, err
	}

	// 4. GasLimit
	var gasLimit uint64
	if err := binary.Read(reader, binary.BigEndian, &gasLimit); err != nil {
		return nil, err
	}

	// 5. GasPrice
	gasPrice, err := readBigIntPrefixed(reader)
	if err != nil {
		return nil, err
	}

	// 6. Data
	var dataLen uint32
	if err := binary.Read(reader, binary.BigEndian, &dataLen); err != nil {
		return nil, err
	}
	txData := make([]byte, dataLen)
	if dataLen > 0 {
		if _, err := reader.Read(txData); err != nil {
			return nil, err
		}
	}

	// 7. Signature components V, R, S
	v, err := readBigIntPrefixed(reader)
	if err != nil {
		return nil, err
	}
	r, err := readBigIntPrefixed(reader)
	if err != nil {
		return nil, err
	}
	s, err := readBigIntPrefixed(reader)
	if err != nil {
		return nil, err
	}

	return &Transaction{
		Nonce:    nonce,
		To:       toAddr,
		Value:    value,
		GasLimit: gasLimit,
		GasPrice: gasPrice,
		Data:     txData,
		V:        v,
		R:        r,
		S:        s,
	}, nil
}

// EncodeHex returns the hex-encoded string of the serialized transaction.
func (tx *Transaction) EncodeHex() (string, error) {
	data, err := tx.Encode()
	if err != nil {
		return "", err
	}
	return "0x" + hex.EncodeToString(data), nil
}

// DecodeHexTransaction parses a hex-encoded raw transaction string into a Transaction.
func DecodeHexTransaction(rawHex string) (*Transaction, error) {
	clean := strings.TrimPrefix(rawHex, "0x")
	clean = strings.TrimPrefix(clean, "0X")
	data, err := hex.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("invalid hex encoding: %w", err)
	}
	return DecodeTransaction(data)
}

func readBigIntPrefixed(reader *bytes.Reader) (*big.Int, error) {
	var l uint16
	if err := binary.Read(reader, binary.BigEndian, &l); err != nil {
		return nil, err
	}
	if l == 0 {
		return big.NewInt(0), nil
	}
	b := make([]byte, l)
	if _, err := reader.Read(b); err != nil {
		return nil, err
	}
	return new(big.Int).SetBytes(b), nil
}

// writeBigIntPrefixed writes a 2-byte big-endian length prefix followed by big.Int.Bytes().
// Handles nil or zero big.Int gracefully as length 0.
func writeBigIntPrefixed(buf *bytes.Buffer, val *big.Int) {
	if val == nil || val.Sign() == 0 {
		buf.Write([]byte{0x00, 0x00})
		return
	}
	bytesVal := val.Bytes()
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(bytesVal)))
	buf.Write(lenBuf[:])
	buf.Write(bytesVal)
}

// Validate performs basic sanity checks on transaction fields.
func (tx *Transaction) Validate() error {
	if tx.Value != nil && tx.Value.Sign() < 0 {
		return errors.New("transaction value cannot be negative")
	}
	if tx.GasPrice != nil && tx.GasPrice.Sign() < 0 {
		return errors.New("gas price cannot be negative")
	}
	if tx.GasLimit == 0 {
		return errors.New("gas limit must be greater than zero")
	}
	return nil
}