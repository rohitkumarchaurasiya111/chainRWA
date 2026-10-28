package mempool_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
)

func setupTestPool(t *testing.T, poolSize int) (*mempool.TxPool, *state.StateDB) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}

	cfg := mempool.TxPoolConfig{
		MaxPoolSize: poolSize,
		MinGasPrice: big.NewInt(1_000_000_000), // 1 Gwei
	}
	pool := mempool.NewTxPool(cfg, stateDB)
	return pool, stateDB
}

func TestTxPoolAdmissionAndValidation(t *testing.T) {
	pool, stateDB := setupTestPool(t, 100)

	privKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	sender := types.Address(crypto.PubkeyToAddress(privKey.PublicKey))

	// Fund sender with 10 ETH
	stateDB.SetBalance(sender, new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18)))
	stateDB.SetNonce(sender, 5)

	recipient := types.MustHexToAddress("0x2222222222222222222222222222222222222222")

	// 1. Valid Transaction (Nonce: 5)
	txValid := types.NewTransaction(5, recipient, big.NewInt(1_000_000), 21000, big.NewInt(2_000_000_000), nil)
	if err := txValid.Sign(privKey); err != nil {
		t.Fatalf("sign failed: %v", err)
	}
	if err := pool.Add(txValid); err != nil {
		t.Fatalf("expected valid tx to be admitted, got: %v", err)
	}
	if pool.Count() != 1 {
		t.Fatalf("expected pool count 1, got %d", pool.Count())
	}

	// 2. Duplicate Transaction -> should be rejected
	if err := pool.Add(txValid); err == nil {
		t.Fatalf("expected error adding duplicate transaction")
	}

	// 3. Stale Nonce (Nonce: 4 < stateNonce 5) -> should be rejected
	txStale := types.NewTransaction(4, recipient, big.NewInt(1_000_000), 21000, big.NewInt(2_000_000_000), nil)
	_ = txStale.Sign(privKey)
	if err := pool.Add(txStale); err == nil {
		t.Fatalf("expected error adding stale nonce transaction")
	}

	// 4. Insufficient Balance -> should be rejected
	poorKey, _ := crypto.GenerateKey()
	poorSender := types.Address(crypto.PubkeyToAddress(poorKey.PublicKey))
	stateDB.SetBalance(poorSender, big.NewInt(100)) // only 100 Wei

	txPoor := types.NewTransaction(0, recipient, big.NewInt(1_000_000_000), 21000, big.NewInt(2_000_000_000), nil)
	_ = txPoor.Sign(poorKey)
	if err := pool.Add(txPoor); err == nil {
		t.Fatalf("expected error adding transaction with insufficient funds")
	}

	// 5. Unsigned Transaction -> should be rejected
	txUnsigned := types.NewTransaction(6, recipient, big.NewInt(1_000_000), 21000, big.NewInt(2_000_000_000), nil)
	if err := pool.Add(txUnsigned); err == nil {
		t.Fatalf("expected error adding unsigned transaction")
	}
}

func TestTxPoolPriorityAndEviction(t *testing.T) {
	// Create bounded pool with capacity of 3
	pool, stateDB := setupTestPool(t, 3)

	privKey, _ := crypto.GenerateKey()
	sender := types.Address(crypto.PubkeyToAddress(privKey.PublicKey))
	stateDB.SetBalance(sender, new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18)))
	stateDB.SetNonce(sender, 0)

	to := types.MustHexToAddress("0x3333333333333333333333333333333333333333")

	// Add Tx1: GasPrice = 10 Gwei, Nonce = 0
	tx1 := types.NewTransaction(0, to, big.NewInt(100), 21000, big.NewInt(10_000_000_000), nil)
	_ = tx1.Sign(privKey)
	_ = pool.Add(tx1)

	// Add Tx2: GasPrice = 30 Gwei, Nonce = 1
	tx2 := types.NewTransaction(1, to, big.NewInt(100), 21000, big.NewInt(30_000_000_000), nil)
	_ = tx2.Sign(privKey)
	_ = pool.Add(tx2)

	// Add Tx3: GasPrice = 20 Gwei, Nonce = 2
	tx3 := types.NewTransaction(2, to, big.NewInt(100), 21000, big.NewInt(20_000_000_000), nil)
	_ = tx3.Sign(privKey)
	_ = pool.Add(tx3)

	// Pool is now at capacity (3 transactions)
	if pool.Count() != 3 {
		t.Fatalf("expected pool count 3, got %d", pool.Count())
	}

	// Verify priority ordering: highest GasPrice first -> Tx2 (30 Gwei), Tx3 (20 Gwei), Tx1 (10 Gwei)
	pending := pool.GetPendingTransactions(3)
	if pending[0].GasPrice.Cmp(big.NewInt(30_000_000_000)) != 0 {
		t.Fatalf("expected highest gas price tx first, got %s", pending[0].GasPrice)
	}
	if pending[1].GasPrice.Cmp(big.NewInt(20_000_000_000)) != 0 {
		t.Fatalf("expected second highest gas price tx second, got %s", pending[1].GasPrice)
	}
	if pending[2].GasPrice.Cmp(big.NewInt(10_000_000_000)) != 0 {
		t.Fatalf("expected lowest gas price tx third, got %s", pending[2].GasPrice)
	}

	// 4. Test Eviction: Add Tx4 with 50 Gwei (higher than Tx1's 10 Gwei)
	// Tx1 should be evicted!
	tx4 := types.NewTransaction(3, to, big.NewInt(100), 21000, big.NewInt(50_000_000_000), nil)
	_ = tx4.Sign(privKey)
	if err := pool.Add(tx4); err != nil {
		t.Fatalf("expected tx4 to evict lowest tx and be admitted, got: %v", err)
	}

	if pool.Count() != 3 {
		t.Fatalf("expected pool to maintain capacity of 3, got %d", pool.Count())
	}
	if pool.Has(tx1.Hash()) {
		t.Fatalf("expected tx1 to have been evicted from pool")
	}
	if !pool.Has(tx4.Hash()) {
		t.Fatalf("expected tx4 to be in pool")
	}

	// 5. Test RemoveConfirmed
	pool.RemoveConfirmed([]*types.Transaction{tx4, tx2})
	if pool.Count() != 1 {
		t.Fatalf("expected pool count to be 1 after removing 2 confirmed txs, got %d", pool.Count())
	}
}
