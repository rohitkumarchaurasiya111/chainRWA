//go:build ignore

package main

import (
	"crypto/ecdsa"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/libp2p/go-libp2p/core/peer"

	"chainRWA/core/consensus"
	"chainRWA/core/types"
	"chainRWA/node"
)

var DefaultTestnetValidatorKeys = []string{
	"b4122d11b3334e2c9430db6ef99e039433ff9ee62820c7ccaa98a004eb7c14a4",
	"4f3edf983ac636a65a842ce7c78d9aa706d3b113bce9c46f30d7d21715b23b1d",
	"6cbed15c793ce57650b9877cf6fa156fbef513c4e6134f022a85b1ffdd59b2a1",
	"6370fd033278c143000cb0902a541dd4940f92e8bc8382d30743651a267d165a",
}

func main() {
	count := flag.Int("nodes", 4, "Number of validator nodes in testnet")
	baseP2P := flag.Int("base-p2p", 9000, "Base P2P listen port")
	baseRPC := flag.Int("base-rpc", 8545, "Base JSON-RPC HTTP port")
	flag.Parse()

	fmt.Println("================================================================================")
	fmt.Printf("   Launching ChainRWA 4-Node Testnet Cluster (%d Validators, n=4, f=1)        \n", *count)
	fmt.Println("================================================================================")

	// Derive Validator Set
	keys := make([]*ecdsa.PrivateKey, *count)
	validators := make([]*consensus.Validator, *count)

	for i := 0; i < *count; i++ {
		k, _ := crypto.HexToECDSA(DefaultTestnetValidatorKeys[i%len(DefaultTestnetValidatorKeys)])
		keys[i] = k
		addr := types.Address(crypto.PubkeyToAddress(k.PublicKey))
		validators[i] = &consensus.Validator{
			Address:     addr,
			VotingPower: 1,
		}
	}
	valSet := consensus.NewValidatorSet(validators)

	// Funder account
	funderKey, _ := crypto.HexToECDSA("9999999999999999999999999999999999999999999999999999999999999999")
	funderAddr := types.Address(crypto.PubkeyToAddress(funderKey.PublicKey))
	genesisAlloc := map[types.Address]*big.Int{
		funderAddr: new(big.Int).Mul(big.NewInt(1_000_000), big.NewInt(1e18)),
	}

	genesis := types.GenesisBlock()
	nodes := make([]*node.Node, *count)

	for i := 0; i < *count; i++ {
		p2pPort := *baseP2P + i
		rpcPort := *baseRPC + i
		dataDir := fmt.Sprintf(".chainrwa/node%d", i)
		_ = os.RemoveAll(dataDir)

		cfg := node.Config{
			DataDir:        dataDir,
			P2PPort:        p2pPort,
			RPCPort:        rpcPort,
			ValidatorKey:   keys[i],
			ValidatorSet:   valSet,
			GenesisBlock:   genesis,
			GenesisAlloc:   genesisAlloc,
			MinGasPrice:    big.NewInt(1_000_000_000),
			MaxPoolSize:    5000,
		}

		daemon, err := node.NewNode(cfg)
		if err != nil {
			fmt.Printf("Failed to create node %d: %v\n", i, err)
			os.Exit(1)
		}
		if err := daemon.Start(); err != nil {
			fmt.Printf("Failed to start node %d: %v\n", i, err)
			os.Exit(1)
		}

		daemon.StartBlockProducer(500 * time.Millisecond)
		nodes[i] = daemon

		if i > 0 {
			// Connect to node 0 directly
			h0Info := peer.AddrInfo{
				ID:    nodes[0].Host.ID(),
				Addrs: nodes[0].Host.Addrs(),
			}
			_ = daemon.Host.Connect(nodes[0].Context(), h0Info)
		}
	}

	time.Sleep(1 * time.Second)

	fmt.Println("\n[✓] All 4 Validator Nodes Active & Meshed in P2P Cluster:")
	for i, n := range nodes {
		fmt.Printf("  • Node #%d: Validator=%s | P2P=%d | RPC=http://127.0.0.1:%d\n",
			i, n.ValidatorAddress.Hex()[:10], *baseP2P+i, *baseRPC+i)
	}
	fmt.Printf("\n• Funder Account: %s (1,000,000 CRWA)\n", funderAddr.Hex())
	fmt.Println("• Press Ctrl+C to stop cluster gracefully...")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nStopping testnet cluster...")
	for _, n := range nodes {
		_ = n.Stop()
	}
	fmt.Println("[✓] Cluster stopped cleanly.")
}
