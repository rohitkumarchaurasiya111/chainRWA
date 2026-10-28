package state_test

import (
	"bytes"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
)

func TestAccountEncoding(t *testing.T) {
	acc := types.NewAccount(42, big.NewInt(1_000_000_000))
	acc.StorageRoot = types.BytesToHash([]byte("mock_storage_root"))
	acc.CodeHash = []byte("mock_contract_code_32_bytes_len!")

	encoded, err := acc.Encode()
	if err != nil {
		t.Fatalf("failed to encode account: %v", err)
	}

	decoded, err := types.DecodeAccount(encoded)
	if err != nil {
		t.Fatalf("failed to decode account: %v", err)
	}

	if decoded.Nonce != acc.Nonce {
		t.Errorf("nonce mismatch: expected %d, got %d", acc.Nonce, decoded.Nonce)
	}
	if decoded.Balance.Cmp(acc.Balance) != 0 {
		t.Errorf("balance mismatch: expected %s, got %s", acc.Balance, decoded.Balance)
	}
	if decoded.StorageRoot != acc.StorageRoot {
		t.Errorf("storageRoot mismatch: expected %s, got %s", acc.StorageRoot.Hex(), decoded.StorageRoot.Hex())
	}
	if !bytes.Equal(decoded.CodeHash, acc.CodeHash) {
		t.Errorf("codeHash mismatch")
	}
}

func TestTrieDeterminismAndPersistence(t *testing.T) {
	memStore := storage.NewMemoryStore()
	trie, err := state.NewTrie(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to create trie: %v", err)
	}

	key1 := []byte("account_alpha")
	val1 := []byte("value_one")
	key2 := []byte("account_beta")
	val2 := []byte("value_two")

	if err := trie.Update(key1, val1); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if err := trie.Update(key2, val2); err != nil {
		t.Fatalf("update failed: %v", err)
	}

	root1 := trie.Hash()
	if root1.IsZero() {
		t.Fatalf("expected non-zero root hash")
	}

	// Commit to backing store
	if err := trie.Commit(memStore); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	// Reload trie from root hash
	trieLoaded, err := state.NewTrie(root1, memStore)
	if err != nil {
		t.Fatalf("failed to reload trie: %v", err)
	}

	got1, err := trieLoaded.Get(key1)
	if err != nil || !bytes.Equal(got1, val1) {
		t.Fatalf("failed to retrieve key1 from reloaded trie: %v", err)
	}

	got2, err := trieLoaded.Get(key2)
	if err != nil || !bytes.Equal(got2, val2) {
		t.Fatalf("failed to retrieve key2 from reloaded trie: %v", err)
	}

	if trieLoaded.Hash() != root1 {
		t.Fatalf("root hash mismatch after reload: %s vs %s", trieLoaded.Hash().Hex(), root1.Hex())
	}
}

func TestStateDBLifecycleAndDiskPersistence(t *testing.T) {
	tempDir := filepath.Join(os.TempDir(), "chainrwa_statedb_test")
	_ = os.RemoveAll(tempDir)
	defer os.RemoveAll(tempDir)

	db, err := storage.NewLevelDBStore(tempDir)
	if err != nil {
		t.Fatalf("failed to open leveldb: %v", err)
	}

	stateDB, err := state.New(types.ZeroHash, db)
	if err != nil {
		t.Fatalf("failed to create statedb: %v", err)
	}

	alice := types.MustHexToAddress("0x1111111111111111111111111111111111111111")
	bob := types.MustHexToAddress("0x2222222222222222222222222222222222222222")

	// Initial allocation to Alice
	initialBal := big.NewInt(10_000)
	stateDB.SetBalance(alice, initialBal)
	stateDB.SetNonce(alice, 1)

	rootBefore := stateDB.IntermediateRoot()
	if rootBefore.IsZero() {
		t.Fatalf("expected non-zero intermediate root")
	}

	// Transfer 3,000 from Alice to Bob
	transferAmt := big.NewInt(3_000)
	if err := stateDB.SubBalance(alice, transferAmt); err != nil {
		t.Fatalf("transfer sub balance failed: %v", err)
	}
	stateDB.AddBalance(bob, transferAmt)
	stateDB.SetNonce(alice, 2)

	rootAfter, err := stateDB.Commit()
	if err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	if rootAfter == rootBefore {
		t.Fatalf("expected state root to mutate following state transitions")
	}

	// Verify in-memory balances
	if stateDB.GetBalance(alice).Cmp(big.NewInt(7_000)) != 0 {
		t.Errorf("alice balance incorrect: %s", stateDB.GetBalance(alice))
	}
	if stateDB.GetBalance(bob).Cmp(big.NewInt(3_000)) != 0 {
		t.Errorf("bob balance incorrect: %s", stateDB.GetBalance(bob))
	}

	// Close database to simulate node shutdown
	if err := db.Close(); err != nil {
		t.Fatalf("failed to close leveldb: %v", err)
	}

	// Reopen database from disk and initialize StateDB using finalized rootAfter
	reopenedDB, err := storage.NewLevelDBStore(tempDir)
	if err != nil {
		t.Fatalf("failed to reopen leveldb: %v", err)
	}
	defer reopenedDB.Close()

	reopenedStateDB, err := state.New(rootAfter, reopenedDB)
	if err != nil {
		t.Fatalf("failed to initialize reopened stateDB: %v", err)
	}

	if reopenedStateDB.GetBalance(alice).Cmp(big.NewInt(7_000)) != 0 {
		t.Errorf("reloaded alice balance incorrect: %s", reopenedStateDB.GetBalance(alice))
	}
	if reopenedStateDB.GetBalance(bob).Cmp(big.NewInt(3_000)) != 0 {
		t.Errorf("reloaded bob balance incorrect: %s", reopenedStateDB.GetBalance(bob))
	}
	if reopenedStateDB.GetNonce(alice) != 2 {
		t.Errorf("reloaded alice nonce incorrect: %d", reopenedStateDB.GetNonce(alice))
	}
	if reopenedStateDB.IntermediateRoot() != rootAfter {
		t.Errorf("reloaded state root mismatch: %s vs %s", reopenedStateDB.IntermediateRoot().Hex(), rootAfter.Hex())
	}
}
