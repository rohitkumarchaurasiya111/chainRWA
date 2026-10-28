package types_test

import (
	"bytes"
	"math/big"
	"testing"

	"chainRWA/core/types"
)

func TestAddressOperations(t *testing.T) {
	validHex := "0x71C95911E9a5D330f4D621842EC243EE1343292e"
	addr, err := types.HexToAddress(validHex)
	if err != nil {
		t.Fatalf("expected valid address, got err: %v", err)
	}

	if !types.IsValidAddress(validHex) {
		t.Errorf("expected IsValidAddress to return true")
	}

	if addr.Hex() != "0x71c95911e9a5d330f4d621842ec243ee1343292e" {
		t.Errorf("unexpected hex output: %s", addr.Hex())
	}

	// Test zero address
	if !types.ZeroAddress.IsZero() {
		t.Errorf("expected ZeroAddress.IsZero() to be true")
	}

	// Test invalid hex length
	_, err = types.HexToAddress("0x1234")
	if err == nil {
		t.Errorf("expected error for short address")
	}

	// Test invalid characters
	_, err = types.HexToAddress("0xzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz")
	if err == nil {
		t.Errorf("expected error for non-hex characters")
	}
}

func TestTransactionDeterminism(t *testing.T) {
	toAddr := types.MustHexToAddress("0x1111111111111111111111111111111111111111")
	tx1 := types.NewTransaction(0, toAddr, big.NewInt(1000), 21000, big.NewInt(10), []byte("token-transfer"))
	tx2 := types.NewTransaction(0, toAddr, big.NewInt(1000), 21000, big.NewInt(10), []byte("token-transfer"))

	hash1 := tx1.SigningHash()
	hash2 := tx2.SigningHash()

	if !bytes.Equal(hash1[:], hash2[:]) {
		t.Errorf("signing hash is non-deterministic: %x vs %x", hash1, hash2)
	}

	// Contract creation check
	deployTx := types.NewContractCreation(1, big.NewInt(0), 100000, big.NewInt(10), []byte("contract-bytecode"))
	if !deployTx.IsContractCreation() {
		t.Errorf("expected IsContractCreation() to return true for nil To")
	}
}

func TestGenesisAndBlockIntegrity(t *testing.T) {
	genesis := types.GenesisBlock()
	genesisHash := genesis.Hash()

	if err := genesis.VerifyIntegrity(); err != nil {
		t.Fatalf("genesis integrity check failed: %v", err)
	}

	// Re-run genesis hash to verify absolute determinism
	genesis2 := types.GenesisBlock()
	if genesis2.Hash() != genesisHash {
		t.Fatalf("genesis hash is non-deterministic")
	}

	// Empty tx root check
	if genesis.Header.TxRoot != types.ZeroHash {
		t.Errorf("expected genesis TxRoot to be ZeroHash, got: %s", genesis.Header.TxRoot.Hex())
	}

	// Create a child block
	toAddr := types.MustHexToAddress("0x2222222222222222222222222222222222222222")
	tx := types.NewTransaction(0, toAddr, big.NewInt(500), 21000, big.NewInt(10), []byte("test"))

	block1 := types.NewBlock(genesisHash, 1, 1700000100, types.ZeroHash, []*types.Transaction{tx})
	if err := block1.VerifyIntegrity(); err != nil {
		t.Fatalf("block 1 integrity check failed: %v", err)
	}

	if block1.Header.ParentHash != genesisHash {
		t.Errorf("block 1 parent hash mismatch")
	}

	if block1.Header.TxRoot.IsZero() {
		t.Errorf("block 1 with transactions should not have ZeroHash as TxRoot")
	}
}
