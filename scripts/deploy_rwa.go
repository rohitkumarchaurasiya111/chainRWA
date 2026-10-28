//go:build ignore

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"chainRWA/contracts"
	"chainRWA/core/types"
	"chainRWA/scripts/rpcclient"
)

type DeploymentManifest struct {
	Timestamp          string `json:"timestamp"`
	RPCURL             string `json:"rpcURL"`
	Deployer           string `json:"deployer"`
	IdentityRegistry   string `json:"identityRegistry"`
	ComplianceModule   string `json:"complianceModule"`
	RWAToken           string `json:"rwaToken"`
	IdentityRegistryTx string `json:"identityRegistryTx"`
	ComplianceModuleTx string `json:"complianceModuleTx"`
	RWATokenTx         string `json:"rwaTokenTx"`
}

func main() {
	rpcURL := flag.String("rpc", "http://127.0.0.1:8545", "Target ChainRWA JSON-RPC HTTP endpoint")
	privKeyHex := flag.String("key", rpcclient.DefaultFunderPrivateKey, "Deployer private key (hex)")
	outPath := flag.String("out", ".chainrwa/deployed_contracts.json", "Path to save deployment manifest")
	flag.Parse()

	client := rpcclient.NewClient(*rpcURL)

	key, err := rpcclient.ParsePrivateKey(*privKeyHex)
	if err != nil {
		fmt.Printf("Error: invalid private key: %v\n", err)
		os.Exit(1)
	}
	deployer := rpcclient.AddressFromKey(key)

	fmt.Println("================================================================================")
	fmt.Println("       ChainRWA ERC-3643 Compliant Smart Contract Suite Deployment              ")
	fmt.Println("================================================================================")
	fmt.Printf("• RPC URL      : %s\n", *rpcURL)
	fmt.Printf("• Deployer     : %s\n", deployer.Hex())

	// Check connectivity and deployer balance
	bal, err := client.GetBalance(deployer)
	if err != nil {
		fmt.Printf("Error: unable to reach ChainRWA RPC at %s: %v\n", *rpcURL, err)
		fmt.Println("Ensure a ChainRWA node or testnet is running (e.g. ./scripts/start-testnet.ps1)")
		os.Exit(1)
	}
	fmt.Printf("• Balance      : %s wei (%s CRWA)\n", bal.String(), new(big.Int).Div(bal, big.NewInt(1e18)).String())

	height, _ := client.BlockNumber()
	fmt.Printf("• Ledger Height: %d\n", height)

	gasPrice := big.NewInt(1_000_000_000)

	// Step 1: Deploy IdentityRegistry
	fmt.Println("\n[1/3] Deploying IdentityRegistry.sol...")
	idCode, err := contracts.EncodeConstructor(contracts.IdentityRegistryBinHex, contracts.IdentityRegistryABI)
	if err != nil {
		fmt.Printf("Error encoding IdentityRegistry constructor: %v\n", err)
		os.Exit(1)
	}

	idTxHash, err := client.SendTransaction(key, nil, big.NewInt(0), 4_000_000, gasPrice, idCode)
	if err != nil {
		fmt.Printf("Error broadcasting IdentityRegistry tx: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  • Tx Submitted: %s\n", idTxHash.Hex())
	fmt.Printf("  • Awaiting finalization in BFT consensus block...")

	idReceipt, err := client.WaitForReceipt(idTxHash, 30*time.Second)
	if err != nil {
		fmt.Printf("\nError waiting for receipt: %v\n", err)
		os.Exit(1)
	}
	idRegistryAddr := types.MustHexToAddress(idReceipt.ContractAddress)
	fmt.Printf(" DONE [Block #%s]\n", idReceipt.BlockNumber)
	fmt.Printf("  [✓] IdentityRegistry deployed at: %s\n", idRegistryAddr.Hex())

	// Step 2: Deploy ComplianceModule
	fmt.Println("\n[2/3] Deploying ComplianceModule.sol...")
	compCode, err := contracts.EncodeConstructor(
		contracts.ComplianceModuleBinHex,
		contracts.ComplianceModuleABI,
		common.Address(idRegistryAddr),
	)
	if err != nil {
		fmt.Printf("Error encoding ComplianceModule constructor: %v\n", err)
		os.Exit(1)
	}

	compTxHash, err := client.SendTransaction(key, nil, big.NewInt(0), 4_000_000, gasPrice, compCode)
	if err != nil {
		fmt.Printf("Error broadcasting ComplianceModule tx: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  • Tx Submitted: %s\n", compTxHash.Hex())
	fmt.Printf("  • Awaiting finalization in BFT consensus block...")

	compReceipt, err := client.WaitForReceipt(compTxHash, 30*time.Second)
	if err != nil {
		fmt.Printf("\nError waiting for receipt: %v\n", err)
		os.Exit(1)
	}
	complianceAddr := types.MustHexToAddress(compReceipt.ContractAddress)
	fmt.Printf(" DONE [Block #%s]\n", compReceipt.BlockNumber)
	fmt.Printf("  [✓] ComplianceModule deployed at: %s\n", complianceAddr.Hex())

	// Step 3: Deploy RWAToken
	fmt.Println("\n[3/3] Deploying RWAToken.sol (ERC-3643 T-REX Asset Standard)...")
	rwaCode, err := contracts.EncodeConstructor(
		contracts.RWATokenBinHex,
		contracts.RWATokenABI,
		"US Treasury Bond RWA",
		"rUSTB",
		uint8(18),
		common.Address(complianceAddr),
	)
	if err != nil {
		fmt.Printf("Error encoding RWAToken constructor: %v\n", err)
		os.Exit(1)
	}

	rwaTxHash, err := client.SendTransaction(key, nil, big.NewInt(0), 6_000_000, gasPrice, rwaCode)
	if err != nil {
		fmt.Printf("Error broadcasting RWAToken tx: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  • Tx Submitted: %s\n", rwaTxHash.Hex())
	fmt.Printf("  • Awaiting finalization in BFT consensus block...")

	rwaReceipt, err := client.WaitForReceipt(rwaTxHash, 30*time.Second)
	if err != nil {
		fmt.Printf("\nError waiting for receipt: %v\n", err)
		os.Exit(1)
	}
	rwaTokenAddr := types.MustHexToAddress(rwaReceipt.ContractAddress)
	fmt.Printf(" DONE [Block #%s]\n", rwaReceipt.BlockNumber)
	fmt.Printf("  [✓] RWAToken deployed at: %s\n", rwaTokenAddr.Hex())

	manifest := DeploymentManifest{
		Timestamp:          time.Now().UTC().Format(time.RFC3339),
		RPCURL:             *rpcURL,
		Deployer:           deployer.Hex(),
		IdentityRegistry:   idRegistryAddr.Hex(),
		ComplianceModule:   complianceAddr.Hex(),
		RWAToken:           rwaTokenAddr.Hex(),
		IdentityRegistryTx: idTxHash.Hex(),
		ComplianceModuleTx: compTxHash.Hex(),
		RWATokenTx:         rwaTxHash.Hex(),
	}

	_ = os.MkdirAll(filepath.Dir(*outPath), 0755)
	manifestJSON, _ := json.MarshalIndent(manifest, "", "  ")
	_ = os.WriteFile(*outPath, manifestJSON, 0644)

	fmt.Println("\n================================================================================")
	fmt.Println("                    DEPLOYMENT SUCCESSFUL - CONTRACT MANIFEST                  ")
	fmt.Println("================================================================================")
	fmt.Printf("• IdentityRegistry : %s\n", idRegistryAddr.Hex())
	fmt.Printf("• ComplianceModule : %s\n", complianceAddr.Hex())
	fmt.Printf("• RWAToken (rUSTB) : %s\n", rwaTokenAddr.Hex())
	fmt.Printf("• Manifest Saved To: %s\n", *outPath)
	fmt.Println("================================================================================")
}
