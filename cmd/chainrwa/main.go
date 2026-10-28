package main

import (
	"crypto/ecdsa"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/core/consensus"
	"chainRWA/core/types"
	"chainRWA/node"
	"chainRWA/p2p"
)

// Known fixed testnet validator private keys for local multi-node testnet demonstration.
// These are deterministic so that all 4 nodes in the testnet derive an identical ValidatorSet.
var DefaultTestnetValidatorKeys = []string{
	"b4122d11b3334e2c9430db6ef99e039433ff9ee62820c7ccaa98a004eb7c14a4",
	"4f3edf983ac636a65a842ce7c78d9aa706d3b113bce9c46f30d7d21715b23b1d",
	"6cbed15c793ce57650b9877cf6fa156fbef513c4e6134f022a85b1ffdd59b2a1",
	"6370fd033278c143000cb0902a541dd4940f92e8bc8382d30743651a267d165a",
}

func main() {
	p2pPort := flag.Int("p2p-port", 9001, "P2P network listen port")
	rpcPort := flag.Int("rpc-port", 8545, "JSON-RPC HTTP/WebSocket listen port")
	bootstrap := flag.String("bootstrap", "", "Comma-separated list of bootstrap multiaddresses")
	dataDir := flag.String("data-dir", ".chainrwa/node1", "Node local storage directory")
	valKeyHex := flag.String("validator-key", "", "Hex-encoded secp256k1 private key for consensus validation")
	nodeIndex := flag.Int("node-index", 0, "Default testnet validator index (0-3) if validator-key not specified")
	flag.Parse()

	fmt.Println("================================================================================")
	fmt.Println("                       ChainRWA: Node Daemon Runner                             ")
	fmt.Println("================================================================================")

	// 1. Resolve Validator Key
	var privKey *ecdsa.PrivateKey
	var err error
	if *valKeyHex != "" {
		privKey, err = crypto.HexToECDSA(strings.TrimPrefix(*valKeyHex, "0x"))
		if err != nil {
			fmt.Printf("Error: invalid validator key: %v\n", err)
			os.Exit(1)
		}
	} else {
		idx := *nodeIndex
		if idx < 0 || idx >= len(DefaultTestnetValidatorKeys) {
			idx = 0
		}
		privKey, _ = crypto.HexToECDSA(DefaultTestnetValidatorKeys[idx])
	}

	valAddr := types.Address(crypto.PubkeyToAddress(privKey.PublicKey))
	fmt.Printf("• Validator Address : %s\n", valAddr.Hex())
	fmt.Printf("• Node Index        : %d\n", *nodeIndex)
	fmt.Printf("• P2P Listen Port   : %d\n", *p2pPort)
	fmt.Printf("• JSON-RPC Port     : %d\n", *rpcPort)
	fmt.Printf("• Storage Directory : %s\n", *dataDir)

	// 2. Build 4-Validator Committee from Default Testnet Keys
	validators := make([]*consensus.Validator, len(DefaultTestnetValidatorKeys))
	for i, hexKey := range DefaultTestnetValidatorKeys {
		k, _ := crypto.HexToECDSA(hexKey)
		validators[i] = &consensus.Validator{
			Address:     types.Address(crypto.PubkeyToAddress(k.PublicKey)),
			VotingPower: 1,
		}
	}
	valSet := consensus.NewValidatorSet(validators)

	// 3. Pre-fund Initial Investor Account in Genesis Alloc
	investorKey, _ := crypto.HexToECDSA("9999999999999999999999999999999999999999999999999999999999999999")
	investorAddr := types.Address(crypto.PubkeyToAddress(investorKey.PublicKey))
	genesisAlloc := map[types.Address]*big.Int{
		investorAddr: new(big.Int).Mul(big.NewInt(1_000_000), big.NewInt(1e18)),
	}

	genesis := types.GenesisBlock()

	// 4. Parse Bootstrap Nodes
	var bootstrapAddrs []string
	if *bootstrap != "" {
		for _, s := range strings.Split(*bootstrap, ",") {
			s = strings.TrimSpace(s)
			if s != "" {
				bootstrapAddrs = append(bootstrapAddrs, s)
			}
		}
	}

	// Deterministic Ed25519 identity key for testnet clustering
	p2pPrivKey, _, _ := p2p.DeterministicIdentity(fmt.Sprintf("chainrwa-validator-p2p-%d", *nodeIndex))

	cfg := node.Config{
		DataDir:        *dataDir,
		P2PPort:        *p2pPort,
		RPCPort:        *rpcPort,
		BootstrapAddrs: bootstrapAddrs,
		ValidatorKey:   privKey,
		P2PKey:         p2pPrivKey,
		ValidatorSet:   valSet,
		GenesisBlock:   genesis,
		GenesisAlloc:   genesisAlloc,
		MinGasPrice:    big.NewInt(1_000_000_000),
		MaxPoolSize:    5000,
	}

	daemon, err := node.NewNode(cfg)
	if err != nil {
		fmt.Printf("Error: failed to initialize node: %v\n", err)
		os.Exit(1)
	}

	if err := daemon.Start(); err != nil {
		fmt.Printf("Error: failed to start node: %v\n", err)
		os.Exit(1)
	}

	// Start autonomous round-robin block producer
	daemon.StartBlockProducer(500 * time.Millisecond)

	multiaddrs, _ := p2p.GetMultiaddresses(daemon.Host)
	fmt.Println("• P2P Multiaddresses:")
	for _, a := range multiaddrs {
		fmt.Printf("  MULTIADDR %s\n", a)
	}
	fmt.Printf("[✓] ChainRWA node daemon started successfully.\n")
	fmt.Printf("    PeerID  : %s\n", daemon.Host.ID().String())
	fmt.Printf("    P2P Port: %d\n", *p2pPort)
	fmt.Printf("    RPC Port: %d\n", *rpcPort)
	fmt.Println("Press Ctrl+C to terminate...")

	// 5. Handle Graceful Shutdown (SIGINT / SIGTERM)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nReceived termination signal. Shutting down daemon gracefully...")
	if err := daemon.Stop(); err != nil {
		fmt.Printf("Error during shutdown: %v\n", err)
	} else {
		fmt.Println("[✓] All databases flushed, P2P streams closed, and libp2p host terminated.")
	}
}
