package p2p_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/libp2p/go-libp2p/core/peer"

	"chainRWA/core/consensus"
	"chainRWA/core/engine"
	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/p2p"
)

func TestHostCreationAndConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h1, err := p2p.NewHost(ctx, p2p.HostConfig{
		ListenAddress: "/ip4/127.0.0.1/tcp/0",
	})
	if err != nil {
		t.Fatalf("failed to create host 1: %v", err)
	}
	defer h1.Close()

	h2, err := p2p.NewHost(ctx, p2p.HostConfig{
		ListenAddress: "/ip4/127.0.0.1/tcp/0",
	})
	if err != nil {
		t.Fatalf("failed to create host 2: %v", err)
	}
	defer h2.Close()

	// Connect h2 to h1
	h1Info := peer.AddrInfo{
		ID:    h1.ID(),
		Addrs: h1.Addrs(),
	}

	if err := h2.Connect(ctx, h1Info); err != nil {
		t.Fatalf("failed to connect h2 to h1: %v", err)
	}

	if len(h1.Network().Peers()) != 1 {
		t.Fatalf("expected h1 to have 1 connected peer, got %d", len(h1.Network().Peers()))
	}
	if len(h2.Network().Peers()) != 1 {
		t.Fatalf("expected h2 to have 1 connected peer, got %d", len(h2.Network().Peers()))
	}
}

func TestGossipSubTransactionAndConsensus(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h1, err := p2p.NewHost(ctx, p2p.HostConfig{ListenAddress: "/ip4/127.0.0.1/tcp/0"})
	if err != nil {
		t.Fatalf("host 1 error: %v", err)
	}
	defer h1.Close()

	h2, err := p2p.NewHost(ctx, p2p.HostConfig{ListenAddress: "/ip4/127.0.0.1/tcp/0"})
	if err != nil {
		t.Fatalf("host 2 error: %v", err)
	}
	defer h2.Close()

	// Connect peers
	if err := h2.Connect(ctx, peer.AddrInfo{ID: h1.ID(), Addrs: h1.Addrs()}); err != nil {
		t.Fatalf("connect error: %v", err)
	}

	receivedTx := make(chan *types.Transaction, 1)
	receivedConsensus := make(chan *p2p.ConsensusMessage, 1)

	// PubSub for Host 2
	ps2, err := p2p.NewPubSubManager(ctx, h2, p2p.PubSubHandlers{
		OnTransaction: func(tx *types.Transaction, sender peer.ID) {
			receivedTx <- tx
		},
		OnConsensus: func(msg *p2p.ConsensusMessage, sender peer.ID) {
			receivedConsensus <- msg
		},
	})
	if err != nil {
		t.Fatalf("ps2 error: %v", err)
	}
	defer ps2.Close()

	// PubSub for Host 1
	ps1, err := p2p.NewPubSubManager(ctx, h1, p2p.PubSubHandlers{})
	if err != nil {
		t.Fatalf("ps1 error: %v", err)
	}
	defer ps1.Close()

	// Wait briefly for GossipSub mesh subscription overlay to warm up
	time.Sleep(300 * time.Millisecond)

	// 1. Publish Transaction from Host 1
	txKey, _ := crypto.GenerateKey()
	to := types.MustHexToAddress("0x7777777777777777777777777777777777777777")
	tx := types.NewTransaction(0, to, big.NewInt(1000), 21000, big.NewInt(20_000_000_000), []byte("rwa_test"))
	_ = tx.Sign(txKey)

	if err := ps1.PublishTransaction(tx); err != nil {
		t.Fatalf("publish tx failed: %v", err)
	}

	select {
	case rx := <-receivedTx:
		if rx.Hash() != tx.Hash() {
			t.Fatalf("expected tx hash %s, got %s", tx.Hash().Hex(), rx.Hash().Hex())
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for gossiped transaction")
	}

	// 2. Publish Consensus Vote from Host 1
	dummyHash, _ := types.HexToHash("0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef")
	vote := &consensus.Vote{
		View:      0,
		BlockHash: dummyHash,
		Type:      consensus.VotePrevote,
		Validator: types.Address(crypto.PubkeyToAddress(txKey.PublicKey)),
	}
	_ = vote.Sign(txKey)

	if err := ps1.PublishVote(vote); err != nil {
		t.Fatalf("publish vote failed: %v", err)
	}

	select {
	case rxMsg := <-receivedConsensus:
		if rxMsg.Type != p2p.PayloadTypeVote {
			t.Fatalf("expected vote payload type, got %s", rxMsg.Type)
		}
		if rxMsg.Vote.BlockHash != vote.BlockHash {
			t.Fatalf("expected vote block hash %s, got %s", vote.BlockHash.Hex(), rxMsg.Vote.BlockHash.Hex())
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for gossiped consensus vote")
	}
}

func TestDirectStreamSyncService(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initialize genesis & blockchain for node 1
	genesis := types.GenesisBlock()
	store1 := storage.NewMemoryStore()
	stateDB1, _ := state.New(genesis.Header.StateRoot, store1)
	txPool1 := mempool.NewTxPool(mempool.DefaultTxPoolConfig, stateDB1)
	bc1, _ := engine.NewBlockchain(genesis, stateDB1, txPool1)

	// Commit Block #1 on node 1
	block1Candidate, _ := bc1.ProposeBlock(nil, 1000)
	cert1 := &consensus.CommitCertificate{
		View:       0,
		BlockHash:  block1Candidate.Hash(),
		TotalPower: 3,
	}
	if err := bc1.CommitBlock(block1Candidate, cert1); err != nil {
		t.Fatalf("commit block 1 error: %v", err)
	}

	if bc1.Height() != 1 {
		t.Fatalf("expected bc1 height 1, got %d", bc1.Height())
	}

	// Create hosts
	h1, _ := p2p.NewHost(ctx, p2p.HostConfig{ListenAddress: "/ip4/127.0.0.1/tcp/0"})
	defer h1.Close()
	h2, _ := p2p.NewHost(ctx, p2p.HostConfig{ListenAddress: "/ip4/127.0.0.1/tcp/0"})
	defer h2.Close()

	// Connect h2 -> h1
	_ = h2.Connect(ctx, peer.AddrInfo{ID: h1.ID(), Addrs: h1.Addrs()})

	// Start sync service on host 1
	_ = p2p.NewSyncService(h1, bc1)

	// Sync service on host 2 (with empty blockchain)
	store2 := storage.NewMemoryStore()
	stateDB2, _ := state.New(genesis.Header.StateRoot, store2)
	txPool2 := mempool.NewTxPool(mempool.DefaultTxPoolConfig, stateDB2)
	bc2, _ := engine.NewBlockchain(genesis, stateDB2, txPool2)
	sync2 := p2p.NewSyncService(h2, bc2)

	// Host 2 requests block range [1, 1] from Host 1
	resp, err := sync2.FetchBlocks(ctx, h1.ID(), 1, 1)
	if err != nil {
		t.Fatalf("fetch blocks error: %v", err)
	}

	if len(resp.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(resp.Blocks))
	}
	if resp.Blocks[0].Hash() != block1Candidate.Hash() {
		t.Fatalf("expected block hash %s, got %s", block1Candidate.Hash().Hex(), resp.Blocks[0].Hash().Hex())
	}
	if len(resp.Certificates) != 1 || resp.Certificates[0].BlockHash != block1Candidate.Hash() {
		t.Fatalf("invalid certificate in sync response")
	}

	// Node 2 commits the fetched block
	if err := bc2.CommitBlock(resp.Blocks[0], resp.Certificates[0]); err != nil {
		t.Fatalf("node 2 failed to commit synced block: %v", err)
	}
	if bc2.Height() != 1 {
		t.Fatalf("expected bc2 height 1, got %d", bc2.Height())
	}
}

func TestDeterministicPeerIDs(t *testing.T) {
	for i := 0; i < 4; i++ {
		_, pub, err := p2p.DeterministicIdentity(fmt.Sprintf("chainrwa-validator-p2p-%d", i))
		if err != nil {
			t.Fatalf("failed to derive identity %d: %v", i, err)
		}
		id, err := peer.IDFromPublicKey(pub)
		if err != nil {
			t.Fatalf("failed to derive peer ID %d: %v", i, err)
		}
		t.Logf("Node %d Peer ID: %s", i, id.String())
	}
}

