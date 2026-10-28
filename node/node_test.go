package node_test

import (
	"context"
	"crypto/ecdsa"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/libp2p/go-libp2p/core/peer"

	"chainRWA/core/consensus"
	"chainRWA/core/types"
	"chainRWA/node"
)

func setupTestCluster(t *testing.T, count int) ([]*node.Node, []*ecdsa.PrivateKey, *consensus.ValidatorSet, *ecdsa.PrivateKey) {
	keys := make([]*ecdsa.PrivateKey, count)
	validators := make([]*consensus.Validator, count)

	for i := 0; i < count; i++ {
		k, err := crypto.GenerateKey()
		if err != nil {
			t.Fatalf("failed to generate key %d: %v", i, err)
		}
		keys[i] = k
		addr := types.Address(crypto.PubkeyToAddress(k.PublicKey))
		validators[i] = &consensus.Validator{
			Address:     addr,
			VotingPower: 1,
		}
	}

	valSet := consensus.NewValidatorSet(validators)

	senderKey, _ := crypto.GenerateKey()
	senderAddr := types.Address(crypto.PubkeyToAddress(senderKey.PublicKey))
	deposit := new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18))

	genesis := types.GenesisBlock()
	nodes := make([]*node.Node, count)

	for i := 0; i < count; i++ {
		p2pPort := 12000 + i
		rpcPort := 18500 + i

		cfg := node.Config{
			DataDir:        ":memory:",
			P2PPort:        p2pPort,
			RPCPort:        rpcPort,
			ValidatorKey:   keys[i],
			ValidatorSet:   valSet,
			GenesisBlock:   genesis,
			GenesisAlloc:   map[types.Address]*big.Int{senderAddr: deposit},
			MinGasPrice:    big.NewInt(1_000_000_000),
			MaxPoolSize:    1000,
		}

		n, err := node.NewNode(cfg)
		if err != nil {
			t.Fatalf("failed to create node %d: %v", i, err)
		}

		if err := n.Start(); err != nil {
			t.Fatalf("failed to start node %d: %v", i, err)
		}
		nodes[i] = n

		if i > 0 {
			// Connect to Node 0 directly
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			h0Info := peer.AddrInfo{
				ID:    nodes[0].Host.ID(),
				Addrs: nodes[0].Host.Addrs(),
			}
			if err := n.Host.Connect(ctx, h0Info); err != nil {
				t.Fatalf("failed to connect node %d to node 0: %v", i, err)
			}
			cancel()
		}
	}

	return nodes, keys, valSet, senderKey
}

func TestNodeP2PTransactionGossipAndConsensus(t *testing.T) {
	nodes, keys, _, senderKey := setupTestCluster(t, 2)
	defer func() {
		for _, n := range nodes {
			_ = n.Stop()
		}
	}()

	// Wait for GossipSub topology
	time.Sleep(500 * time.Millisecond)

	// 1. Submit Transaction via Node 0 and assert it gossips to Node 1
	to := types.MustHexToAddress("0x9999999999999999999999999999999999999999")
	tx := types.NewTransaction(0, to, big.NewInt(1_000_000), 21000, big.NewInt(30_000_000_000), nil)
	_ = tx.Sign(senderKey)

	// Node 0 admits transaction and broadcasts
	if err := nodes[0].TxPool.Add(tx); err != nil {
		t.Fatalf("node 0 failed to add tx: %v", err)
	}
	_ = nodes[0].BroadcastTx(tx)

	// Node 1 should receive it via GossipSub into its TxPool
	var received bool
	for attempt := 0; attempt < 30; attempt++ {
		if nodes[1].TxPool.Has(tx.Hash()) {
			received = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if !received {
		t.Fatalf("node 1 failed to receive gossiped transaction in TxPool")
	}

	// 2. Test BFT Consensus over P2P Wire
	// Node 0 is leader for view 0. It proposes a block.
	proposal, err := nodes[0].ProposeBlock(uint64(time.Now().Unix()))
	if err != nil {
		t.Fatalf("node 0 failed to propose block: %v", err)
	}

	if proposal == nil {
		t.Fatalf("expected valid proposal")
	}

	// Wait for consensus votes and block finalization to propagate
	time.Sleep(600 * time.Millisecond)

	// Assert Node 0 committed block
	if nodes[0].Blockchain.Height() != 1 {
		t.Fatalf("expected node 0 height 1, got %d", nodes[0].Blockchain.Height())
	}

	// Verify mempool pruning on Node 0
	if nodes[0].TxPool.Count() != 0 {
		t.Fatalf("expected confirmed tx evicted from node 0 mempool, got count %d", nodes[0].TxPool.Count())
	}
	_ = keys
}
