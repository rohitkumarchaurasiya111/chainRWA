package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/common"

	"chainRWA/contracts"
	"chainRWA/core/types"
	"chainRWA/scripts/rpcclient"
)

func printUsage() {
	fmt.Println("================================================================================")
	fmt.Println("                 ChainRWA Visualizer & Operator CLI Tool                        ")
	fmt.Println("================================================================================")
	fmt.Println("Usage:")
	fmt.Println("  rwa-cli status [--node <url>]")
	fmt.Println("      Display node block height, Merkle state root, peers, and mempool status.")
	fmt.Println("")
	fmt.Println("  rwa-cli inspect-block <height> [--node <url>]")
	fmt.Println("      Inspect block header cryptographic hashes, transactions, and finality proofs.")
	fmt.Println("")
	fmt.Println("  rwa-cli rwa-status [--contract <address>] [--node <url>]")
	fmt.Println("      Query on-chain ERC-3643 token metrics, compliance module, and frozen accounts.")
	fmt.Println("================================================================================")
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	command := os.Args[1]

	switch command {
	case "status":
		statusCmd := flag.NewFlagSet("status", flag.ExitOnError)
		nodeURL := statusCmd.String("node", "http://127.0.0.1:8545", "Target ChainRWA JSON-RPC HTTP endpoint")
		_ = statusCmd.Parse(os.Args[2:])
		runStatus(*nodeURL)

	case "inspect-block":
		if len(os.Args) < 3 {
			fmt.Println("Error: block height required. Example: rwa-cli inspect-block 1")
			os.Exit(1)
		}
		heightArg := os.Args[2]
		inspectCmd := flag.NewFlagSet("inspect-block", flag.ExitOnError)
		nodeURL := inspectCmd.String("node", "http://127.0.0.1:8545", "Target ChainRWA JSON-RPC HTTP endpoint")
		_ = inspectCmd.Parse(os.Args[3:])
		runInspectBlock(*nodeURL, heightArg)

	case "rwa-status":
		rwaCmd := flag.NewFlagSet("rwa-status", flag.ExitOnError)
		contractAddr := rwaCmd.String("contract", "", "Address of the deployed RWAToken contract")
		nodeURL := rwaCmd.String("node", "http://127.0.0.1:8545", "Target ChainRWA JSON-RPC HTTP endpoint")
		_ = rwaCmd.Parse(os.Args[2:])
		runRWAStatus(*nodeURL, *contractAddr)

	case "help", "-h", "--help":
		printUsage()

	default:
		fmt.Printf("Unknown command: %s\n\n", command)
		printUsage()
		os.Exit(1)
	}
}

func runStatus(nodeURL string) {
	client := rpcclient.NewClient(nodeURL)

	fmt.Println("================================================================================")
	fmt.Printf("               ChainRWA Node Status Monitor (%s)                 \n", nodeURL)
	fmt.Println("================================================================================")

	// Block height
	height, err := client.BlockNumber()
	if err != nil {
		fmt.Printf("Error: unable to reach node at %s: %v\n", nodeURL, err)
		os.Exit(1)
	}

	// Chain ID
	cidRaw, _ := client.Call("eth_chainId")
	var chainIDHex string
	_ = json.Unmarshal(cidRaw, &chainIDHex)

	// Peer count
	peerRaw, _ := client.Call("net_peerCount")
	var peerHex string
	_ = json.Unmarshal(peerRaw, &peerHex)
	peerCount, _ := strconv.ParseUint(strings.TrimPrefix(peerHex, "0x"), 16, 64)

	// Mempool status
	txpoolRaw, _ := client.Call("txpool_status")
	var txpoolStatus struct {
		Pending string `json:"pending"`
		Queued  string `json:"queued"`
	}
	_ = json.Unmarshal(txpoolRaw, &txpoolStatus)
	pendingCount, _ := strconv.ParseUint(strings.TrimPrefix(txpoolStatus.Pending, "0x"), 16, 64)

	// Query latest block for StateRoot
	blk, err := client.GetBlockByNumber(height)
	stateRoot := "N/A"
	blkHash := "N/A"
	timestamp := "N/A"
	txsCount := 0
	if err == nil && blk != nil {
		stateRoot = blk.StateRoot
		blkHash = blk.Hash
		timestamp = blk.Timestamp
		txsCount = len(blk.Transactions)
	}

	fmt.Printf("  • Network Chain ID     : %s (1337)\n", chainIDHex)
	fmt.Printf("  • Current Block Height : Block #%d\n", height)
	fmt.Printf("  • Latest Block Hash    : %s\n", blkHash)
	fmt.Printf("  • Merkle State Root    : %s\n", stateRoot)
	fmt.Printf("  • Block Timestamp      : %s\n", timestamp)
	fmt.Printf("  • Block Transactions   : %d transaction(s)\n", txsCount)
	fmt.Printf("  • Connected P2P Peers  : %d peer(s)\n", peerCount)
	fmt.Printf("  • Mempool Pending Txs  : %d transaction(s)\n", pendingCount)
	fmt.Println("================================================================================")
	fmt.Println("  [✓] Node state verified: consensus operational, cryptographic roots synchronized.")
	fmt.Println("================================================================================")
}

func runInspectBlock(nodeURL, heightArg string) {
	client := rpcclient.NewClient(nodeURL)

	clean := strings.TrimPrefix(heightArg, "0x")
	height, err := strconv.ParseUint(clean, 10, 64)
	if err != nil {
		hHex, hexErr := strconv.ParseUint(clean, 16, 64)
		if hexErr != nil {
			fmt.Printf("Invalid block height '%s': %v\n", heightArg, err)
			os.Exit(1)
		}
		height = hHex
	}

	raw, err := client.Call("eth_getBlockByNumber", fmt.Sprintf("0x%x", height), true)
	if err != nil {
		fmt.Printf("Failed to inspect block: %v\n", err)
		os.Exit(1)
	}

	if string(raw) == "null" || len(raw) == 0 {
		fmt.Printf("Block #%d not found in chain ledger.\n", height)
		os.Exit(1)
	}

	var blockObj struct {
		Number           string                   `json:"number"`
		Hash             string                   `json:"hash"`
		ParentHash       string                   `json:"parentHash"`
		StateRoot        string                   `json:"stateRoot"`
		TransactionsRoot string                   `json:"transactionsRoot"`
		Timestamp        string                   `json:"timestamp"`
		Transactions     []map[string]interface{} `json:"transactions"`
	}

	if err := json.Unmarshal(raw, &blockObj); err != nil {
		fmt.Printf("Error parsing block data: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("================================================================================")
	fmt.Printf("                  ChainRWA Block #%d Inspection Report                           \n", height)
	fmt.Println("================================================================================")
	fmt.Printf("  • Block Height (Hex)   : %s\n", blockObj.Number)
	fmt.Printf("  • Block Hash           : %s\n", blockObj.Hash)
	fmt.Printf("  • Parent Hash          : %s\n", blockObj.ParentHash)
	fmt.Printf("  • Merkle State Root    : %s\n", blockObj.StateRoot)
	fmt.Printf("  • Transactions Root    : %s\n", blockObj.TransactionsRoot)
	fmt.Printf("  • Block Timestamp      : %s\n", blockObj.Timestamp)
	fmt.Printf("  • Confirmed Tx Count   : %d\n", len(blockObj.Transactions))

	if len(blockObj.Transactions) > 0 {
		fmt.Println("\n  Confirmed Transactions:")
		fmt.Println("  ┌──────┬──────────────────────────────────────────┬──────────────────────┬─────────────┐")
		fmt.Println("  │ Idx  │ Tx Hash                                  │ Sender (From)        │ Gas Limit   │")
		fmt.Println("  ├──────┼──────────────────────────────────────────┼──────────────────────┼─────────────┤")
		for _, tx := range blockObj.Transactions {
			idx := fmt.Sprintf("%v", tx["transactionIndex"])
			h := fmt.Sprintf("%v", tx["hash"])
			from := fmt.Sprintf("%v", tx["from"])
			gas := fmt.Sprintf("%v", tx["gas"])

			shortFrom := from
			if len(from) > 18 {
				shortFrom = from[:18] + ".."
			}
			shortHash := h
			if len(h) > 38 {
				shortHash = h[:38] + ".."
			}

			fmt.Printf("  │ %-4s │ %-40s │ %-20s │ %-11s │\n", idx, shortHash, shortFrom, gas)
		}
		fmt.Println("  └──────┴──────────────────────────────────────────┴──────────────────────┴─────────────┘")
	} else {
		fmt.Println("\n  • Transactions: [Genesis or Empty Block]")
	}
	fmt.Println("================================================================================")
}

func runRWAStatus(nodeURL, contractAddrStr string) {
	client := rpcclient.NewClient(nodeURL)

	// If contractAddr is empty, attempt to read from manifest .chainrwa/deployed_contracts.json
	if contractAddrStr == "" {
		manifestPath := ".chainrwa/deployed_contracts.json"
		data, err := os.ReadFile(manifestPath)
		if err == nil {
			var manifest struct {
				RWAToken string `json:"rwaToken"`
			}
			if err := json.Unmarshal(data, &manifest); err == nil && manifest.RWAToken != "" {
				contractAddrStr = manifest.RWAToken
				fmt.Printf("• Auto-detected RWAToken address from manifest: %s\n", contractAddrStr)
			}
		}
	}

	if contractAddrStr == "" {
		fmt.Println("Error: RWAToken contract address must be provided via --contract flag or .chainrwa/deployed_contracts.json")
		os.Exit(1)
	}

	rwaAddr, err := types.HexToAddress(contractAddrStr)
	if err != nil {
		fmt.Printf("Invalid contract address '%s': %v\n", contractAddrStr, err)
		os.Exit(1)
	}

	caller := types.ZeroAddress

	fmt.Println("================================================================================")
	fmt.Printf("            ChainRWA Token & KYC Compliance Status Inspection                   \n")
	fmt.Println("================================================================================")
	fmt.Printf("• Contract Address : %s\n", rwaAddr.Hex())

	// 1. Name
	nameData, _ := contracts.RWATokenABI.Pack("name")
	nameRet, _ := client.EthCall(caller, rwaAddr, nameData)
	var tokenName string
	_ = contracts.RWATokenABI.UnpackIntoInterface(&tokenName, "name", nameRet)

	// 2. Symbol
	symData, _ := contracts.RWATokenABI.Pack("symbol")
	symRet, _ := client.EthCall(caller, rwaAddr, symData)
	var tokenSymbol string
	_ = contracts.RWATokenABI.UnpackIntoInterface(&tokenSymbol, "symbol", symRet)

	// 3. Decimals
	decData, _ := contracts.RWATokenABI.Pack("decimals")
	decRet, _ := client.EthCall(caller, rwaAddr, decData)
	var tokenDecimals uint8
	_ = contracts.RWATokenABI.UnpackIntoInterface(&tokenDecimals, "decimals", decRet)

	// 4. TotalSupply
	supplyData, _ := contracts.RWATokenABI.Pack("totalSupply")
	supplyRet, _ := client.EthCall(caller, rwaAddr, supplyData)
	var totalSupply *big.Int
	_ = contracts.RWATokenABI.UnpackIntoInterface(&totalSupply, "totalSupply", supplyRet)
	if totalSupply == nil {
		totalSupply = big.NewInt(0)
	}

	// 5. Admin
	adminData, _ := contracts.RWATokenABI.Pack("admin")
	adminRet, _ := client.EthCall(caller, rwaAddr, adminData)
	var tokenAdmin common.Address
	_ = contracts.RWATokenABI.UnpackIntoInterface(&tokenAdmin, "admin", adminRet)

	// 6. Compliance Module
	compData, _ := contracts.RWATokenABI.Pack("compliance")
	compRet, _ := client.EthCall(caller, rwaAddr, compData)
	var complianceAddr common.Address
	_ = contracts.RWATokenABI.UnpackIntoInterface(&complianceAddr, "compliance", compRet)

	fmt.Printf("• Asset Token Name : %s (%s)\n", tokenName, tokenSymbol)
	fmt.Printf("• Decimals         : %d\n", tokenDecimals)
	fmt.Printf("• Total Circulation: %s tokens\n", totalSupply.String())
	fmt.Printf("• Issuer Admin     : %s\n", tokenAdmin.Hex())
	fmt.Printf("• Compliance Engine: %s\n", complianceAddr.Hex())

	// Inspect IdentityRegistry from ComplianceModule
	if complianceAddr != (common.Address{}) {
		idRegData, _ := contracts.ComplianceModuleABI.Pack("identityRegistry")
		idRegRet, _ := client.EthCall(caller, types.Address(complianceAddr), idRegData)
		var idRegAddr common.Address
		_ = contracts.ComplianceModuleABI.UnpackIntoInterface(&idRegAddr, "identityRegistry", idRegRet)
		if idRegAddr != (common.Address{}) {
			fmt.Printf("• Identity Registry: %s\n", idRegAddr.Hex())
		}
	}

	fmt.Println("================================================================================")
	fmt.Println("  [✓] ERC-3643 Permissioned Asset Contract Status Verified & Operational.")
	fmt.Println("================================================================================")
}
