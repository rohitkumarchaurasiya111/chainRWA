package engine_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/core/consensus"
	"chainRWA/core/engine"
	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
)

func TestBlockchainBlockLifecycle(t *testing.T) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}

	// Fund sender prior to genesis state commitment
	key, _ := crypto.GenerateKey()
	sender := types.Address(crypto.PubkeyToAddress(key.PublicKey))
	stateDB.SetBalance(sender, new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18)))
	stateDB.SetNonce(sender, 0)

	genesis := types.GenesisBlock()
	genesisRoot, _ := stateDB.Commit()
	genesis.Header.StateRoot = genesisRoot

	txPool := mempool.NewTxPool(mempool.DefaultTxPoolConfig, stateDB)

	bc, err := engine.NewBlockchain(genesis, stateDB, txPool)
	if err != nil {
		t.Fatalf("failed to init blockchain: %v", err)
	}

	if bc.Height() != 0 {
		t.Fatalf("expected initial height 0, got %d", bc.Height())
	}

	recipient := types.MustHexToAddress("0x7777777777777777777777777777777777777777")
	tx := types.NewTransaction(0, recipient, big.NewInt(1_000_000), 21000, big.NewInt(2_000_000_000), nil)
	_ = tx.Sign(key)

	if err := txPool.Add(tx); err != nil {
		t.Fatalf("failed to add tx to pool: %v", err)
	}

	// Leader proposes block
	candidateBlock, err := bc.ProposeBlock([]*types.Transaction{tx}, 1700000001)
	if err != nil {
		t.Fatalf("propose block failed: %v", err)
	}

	// Non-leader verifies proposal via VerifyAndExecute
	computedRoot, err := bc.VerifyAndExecute(candidateBlock)
	if err != nil {
		t.Fatalf("verify and execute failed: %v", err)
	}
	if computedRoot != candidateBlock.Header.StateRoot {
		t.Fatalf("state root mismatch: computed %s, header %s", computedRoot.Hex(), candidateBlock.Header.StateRoot.Hex())
	}

	// Commit block with certificate
	cert := &consensus.CommitCertificate{
		View:       0,
		BlockHash:  candidateBlock.Hash(),
		TotalPower: 3,
	}

	if err := bc.CommitBlock(candidateBlock, cert); err != nil {
		t.Fatalf("failed to commit block: %v", err)
	}

	if bc.Height() != 1 {
		t.Fatalf("expected height 1 after commit, got %d", bc.Height())
	}

	// Assert confirmed tx was pruned from mempool
	if txPool.Count() != 0 {
		t.Fatalf("expected txpool to be empty after commit, got %d", txPool.Count())
	}

	// Assert balance was deducted in committed state
	if bc.StateDB().GetBalance(recipient).Cmp(big.NewInt(1_000_000)) != 0 {
		t.Fatalf("recipient balance mismatch after block execution")
	}
}
