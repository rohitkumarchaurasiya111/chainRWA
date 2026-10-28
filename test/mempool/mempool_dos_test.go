package mempool_test

import (
	"crypto/ecdsa"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
)

// TestMempoolInvalidFloodDoS verifies that the mempool rejects invalid transactions
// at the gate without leaking memory or admitting unverified transactions into storage.
func TestMempoolInvalidFloodDoS(t *testing.T) {
	store := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, store)
	require.NoError(t, err)

	cfg := mempool.TxPoolConfig{
		MaxPoolSize: 5000,
		MinGasPrice: big.NewInt(1_000_000_000), // 1 Gwei
	}
	pool := mempool.NewTxPool(cfg, stateDB)

	fundedKey, err := crypto.GenerateKey()
	require.NoError(t, err)
	fundedAddr := types.Address(crypto.PubkeyToAddress(fundedKey.PublicKey))

	// Fund sender with only 1,000 wei (far below transaction cost)
	stateDB.SetBalance(fundedAddr, big.NewInt(1000))
	stateDB.SetNonce(fundedAddr, 5) // current nonce is 5

	targetAddr := types.MustHexToAddress("0x7777777777777777777777777777777777777777")
	floodCount := 10_000

	rejectedCount := 0

	for i := 0; i < floodCount; i++ {
		var tx *types.Transaction

		category := i % 4
		switch category {
		case 0:
			// 1. Bad/Garbage ECDSA Signature
			tx = types.NewTransaction(5, targetAddr, big.NewInt(10), 21_000, big.NewInt(1_000_000_000), nil)
			tx.R = big.NewInt(1)
			tx.S = big.NewInt(1)
			tx.V = big.NewInt(27)

		case 1:
			// 2. Insufficient Balance (tx cost > balance)
			tx = types.NewTransaction(5, targetAddr, big.NewInt(10_000_000_000), 21_000, big.NewInt(1_000_000_000), nil)
			err := tx.Sign(fundedKey)
			require.NoError(t, err)

		case 2:
			// 3. Stale Nonce (tx nonce 2 < state nonce 5)
			tx = types.NewTransaction(2, targetAddr, big.NewInt(10), 21_000, big.NewInt(1_000_000_000), nil)
			err := tx.Sign(fundedKey)
			require.NoError(t, err)

		case 3:
			// 4. Gas Price below minimum threshold (0.5 Gwei < 1 Gwei)
			tx = types.NewTransaction(5, targetAddr, big.NewInt(10), 21_000, big.NewInt(500_000_000), nil)
			err := tx.Sign(fundedKey)
			require.NoError(t, err)
		}

		err := pool.Add(tx)
		if err != nil {
			rejectedCount++
		}
	}

	require.Equal(t, floodCount, rejectedCount, "Every single invalid transaction must be rejected at the gate")
	require.Equal(t, 0, pool.Count(), "Mempool count must remain 0 after 10,000 invalid transactions flood")
}

// TestMempoolCapacityEvictionPolicy verifies that when the pool reaches MaxPoolSize,
// transactions with the lowest GasPrice are evicted first to admit higher fee transactions,
// while underpriced transactions are rejected with ErrPoolFull.
func TestMempoolCapacityEvictionPolicy(t *testing.T) {
	store := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, store)
	require.NoError(t, err)

	maxPool := 50
	cfg := mempool.TxPoolConfig{
		MaxPoolSize: maxPool,
		MinGasPrice: big.NewInt(1_000_000_000), // 1 Gwei
	}
	pool := mempool.NewTxPool(cfg, stateDB)

	targetAddr := types.MustHexToAddress("0x8888888888888888888888888888888888888888")

	// Create 50 distinct senders with sufficient balances
	keys := make([]*ecdsa.PrivateKey, maxPool)
	txs := make([]*types.Transaction, maxPool)

	for i := 0; i < maxPool; i++ {
		k, err := crypto.GenerateKey()
		require.NoError(t, err)
		keys[i] = k
		addr := types.Address(crypto.PubkeyToAddress(k.PublicKey))

		stateDB.SetBalance(addr, new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18)))
		stateDB.SetNonce(addr, 0)

		// GasPrice ranges from 1 Gwei to 50 Gwei: (i + 1) * 1 Gwei
		gp := new(big.Int).Mul(big.NewInt(int64(i+1)), big.NewInt(1_000_000_000))
		tx := types.NewTransaction(0, targetAddr, big.NewInt(100), 21_000, gp, nil)
		err = tx.Sign(k)
		require.NoError(t, err)

		txs[i] = tx
		err = pool.Add(tx)
		require.NoError(t, err)
	}

	require.Equal(t, maxPool, pool.Count(), "Mempool should be at capacity (50 txs)")

	lowestTx := txs[0] // 1 Gwei transaction
	require.True(t, pool.Has(lowestTx.Hash()), "Lowest tx should be in pool initially")

	// 1. Attempt to add a transaction that has lower gas price than current lowest (e.g. 0.5 Gwei)
	// (or lower than lowest when pool is full)
	cheapKey, _ := crypto.GenerateKey()
	cheapAddr := types.Address(crypto.PubkeyToAddress(cheapKey.PublicKey))
	stateDB.SetBalance(cheapAddr, new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18)))
	underpricedTx := types.NewTransaction(0, targetAddr, big.NewInt(100), 21_000, big.NewInt(1_000_000_000), nil) // 1 Gwei
	_ = underpricedTx.Sign(cheapKey)

	err = pool.Add(underpricedTx)
	require.ErrorIs(t, err, mempool.ErrPoolFull, "Transaction <= lowest gas price in full pool must be rejected")
	require.Equal(t, maxPool, pool.Count())

	// 2. Add a high-fee transaction (100 Gwei) -> Lowest tx (1 Gwei) MUST be evicted!
	highKey, _ := crypto.GenerateKey()
	highAddr := types.Address(crypto.PubkeyToAddress(highKey.PublicKey))
	stateDB.SetBalance(highAddr, new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18)))

	highFeeGP := new(big.Int).Mul(big.NewInt(100), big.NewInt(1_000_000_000)) // 100 Gwei
	highFeeTx := types.NewTransaction(0, targetAddr, big.NewInt(100), 21_000, highFeeGP, nil)
	err = highFeeTx.Sign(highKey)
	require.NoError(t, err)

	err = pool.Add(highFeeTx)
	require.NoError(t, err, "High fee transaction should be accepted and trigger eviction")
	require.Equal(t, maxPool, pool.Count(), "Pool count should remain capped at maxPool")

	// Assert that lowestTx (1 Gwei) was evicted from the pool
	require.False(t, pool.Has(lowestTx.Hash()), "Lowest gas price transaction (1 Gwei) must have been evicted")
	// Assert that highFeeTx (100 Gwei) is retained in the pool
	require.True(t, pool.Has(highFeeTx.Hash()), "High fee transaction (100 Gwei) must be present in the pool")

	// 3. Verify GetPendingTransactions prioritizes highest gas prices
	pending := pool.GetPendingTransactions(5)
	require.Len(t, pending, 5)
	require.Equal(t, highFeeTx.Hash(), pending[0].Hash(), "Top pending transaction must be the 100 Gwei tx")
}
