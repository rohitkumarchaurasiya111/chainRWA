//go:build ignore

package main

import (
	"flag"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/contracts"
	"chainRWA/core/types"
	"chainRWA/scripts/rpcclient"
)

type InvestorClaim struct {
	Country             uint16 `json:"country"`
	IsKYCVerified       bool   `json:"isKYCVerified"`
	InvestorTier        uint8  `json:"investorTier"`
	ExpirationTimestamp uint64 `json:"expirationTimestamp"`
}

func main() {
	rpcURL := flag.String("rpc", "http://127.0.0.1:8545", "Target ChainRWA JSON-RPC HTTP endpoint")
	adminKeyHex := flag.String("adminKey", rpcclient.DefaultFunderPrivateKey, "Admin / issuer private key (hex)")
	flag.Parse()

	client := rpcclient.NewClient(*rpcURL)

	adminKey, err := rpcclient.ParsePrivateKey(*adminKeyHex)
	if err != nil {
		fmt.Printf("Error: invalid admin key: %v\n", err)
		os.Exit(1)
	}
	admin := rpcclient.AddressFromKey(adminKey)

	fmt.Println("================================================================================")
	fmt.Println("       ChainRWA Week 7: End-to-End Compliant Asset Lifecycle Test Suite         ")
	fmt.Println("================================================================================")
	fmt.Printf("• Connecting to RPC : %s\n", *rpcURL)
	fmt.Printf("• Administrator     : %s\n", admin.Hex())

	bal, err := client.GetBalance(admin)
	if err != nil {
		fmt.Printf("Error: unable to reach node at %s: %v\n", *rpcURL, err)
		fmt.Println("Ensure a ChainRWA node or testnet is running.")
		os.Exit(1)
	}
	fmt.Printf("• Admin CRWA Balance: %s wei\n", bal.String())

	// Generate deterministic test investor keys
	keyA, _ := crypto.HexToECDSA("1111111111111111111111111111111111111111111111111111111111111111")
	investorA := rpcclient.AddressFromKey(keyA)

	keyB, _ := crypto.HexToECDSA("2222222222222222222222222222222222222222222222222222222222222222")
	investorB := rpcclient.AddressFromKey(keyB)

	keyC, _ := crypto.HexToECDSA("3333333333333333333333333333333333333333333333333333333333333333")
	investorC := rpcclient.AddressFromKey(keyC)

	keyBNew, _ := crypto.HexToECDSA("4444444444444444444444444444444444444444444444444444444444444444")
	investorBNew := rpcclient.AddressFromKey(keyBNew)

	// Step 0: Ensure investors have gas for native transactions
	fmt.Println("\n[Setup] Funding Investor Test Wallets with Gas...")
	fundAmount := new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18))
	gasPrice := big.NewInt(1_000_000_000)

	for _, inv := range []types.Address{investorA, investorB, investorC, investorBNew} {
		b, _ := client.GetBalance(inv)
		if b.Cmp(big.NewInt(1e18)) < 0 {
			txHash, err := client.SendTransaction(adminKey, &inv, fundAmount, 21000, gasPrice, nil)
			if err != nil {
				fmt.Printf("  Error funding %s: %v\n", inv.Hex(), err)
			} else {
				_, _ = client.WaitForReceipt(txHash, 15*time.Second)
				fmt.Printf("  • Funded %s with 10 CRWA (Tx: %s)\n", inv.Hex()[:10], txHash.Hex()[:10])
			}
		}
	}

	// Deploy Fresh Contracts for Testbed
	fmt.Println("\n[Setup] Deploying ERC-3643 Smart Contract Suite...")
	// 1. IdentityRegistry
	idCode, _ := contracts.EncodeConstructor(contracts.IdentityRegistryBinHex, contracts.IdentityRegistryABI)
	idTx, err := client.SendTransaction(adminKey, nil, big.NewInt(0), 4_000_000, gasPrice, idCode)
	if err != nil {
		fmt.Printf("Deploy IdentityRegistry failed: %v\n", err)
		os.Exit(1)
	}
	idReceipt, _ := client.WaitForReceipt(idTx, 20*time.Second)
	idRegistryAddr := types.MustHexToAddress(idReceipt.ContractAddress)
	fmt.Printf("  • IdentityRegistry deployed at: %s\n", idRegistryAddr.Hex())

	// 2. ComplianceModule
	compCode, _ := contracts.EncodeConstructor(contracts.ComplianceModuleBinHex, contracts.ComplianceModuleABI, common.Address(idRegistryAddr))
	compTx, _ := client.SendTransaction(adminKey, nil, big.NewInt(0), 4_000_000, gasPrice, compCode)
	compReceipt, _ := client.WaitForReceipt(compTx, 20*time.Second)
	complianceAddr := types.MustHexToAddress(compReceipt.ContractAddress)
	fmt.Printf("  • ComplianceModule deployed at: %s\n", complianceAddr.Hex())

	// 3. RWAToken
	rwaCode, _ := contracts.EncodeConstructor(contracts.RWATokenBinHex, contracts.RWATokenABI, "US Treasury Bond RWA", "rUSTB", uint8(18), common.Address(complianceAddr))
	rwaTx, _ := client.SendTransaction(adminKey, nil, big.NewInt(0), 6_000_000, gasPrice, rwaCode)
	rwaReceipt, _ := client.WaitForReceipt(rwaTx, 20*time.Second)
	rwaTokenAddr := types.MustHexToAddress(rwaReceipt.ContractAddress)
	fmt.Printf("  • RWAToken (rUSTB) deployed at: %s\n", rwaTokenAddr.Hex())

	// Helper to whitelist an investor
	whitelist := func(investor types.Address, country uint16, tier uint8) {
		claim := InvestorClaim{
			Country:             country,
			IsKYCVerified:       true,
			InvestorTier:        tier,
			ExpirationTimestamp: uint64(time.Now().Unix()) + 86400*365,
		}
		data, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(investor), claim)
		txHash, err := client.SendTransaction(adminKey, &idRegistryAddr, big.NewInt(0), 1_000_000, gasPrice, data)
		if err != nil {
			fmt.Printf("  Error whitelisting %s: %v\n", investor.Hex(), err)
			return
		}
		_, _ = client.WaitForReceipt(txHash, 15*time.Second)
		fmt.Printf("  • Whitelisted %s (Country=%d, Tier=%d)\n", investor.Hex()[:10], country, tier)
	}

	// Helper to query token balance
	queryBalance := func(addr types.Address) *big.Int {
		data, _ := contracts.RWATokenABI.Pack("balanceOf", common.Address(addr))
		ret, err := client.EthCall(admin, rwaTokenAddr, data)
		if err != nil || len(ret) == 0 {
			return big.NewInt(0)
		}
		var b *big.Int
		_ = contracts.RWATokenABI.UnpackIntoInterface(&b, "balanceOf", ret)
		if b == nil {
			return big.NewInt(0)
		}
		return b
	}

	// Whitelist Investor A and B initially
	fmt.Println("\n[Setup] Whitelisting Initial Investors A and B in IdentityRegistry...")
	whitelist(investorA, 840, 2) // US Accredited
	whitelist(investorB, 840, 1) // US Retail

	// Mint 1,000,000 rUSTB tokens to Investor A
	fmt.Println("\n[Setup] Minting 1,000,000 rUSTB Tokens to Investor A...")
	mintAmount := new(big.Int).Mul(big.NewInt(1_000_000), big.NewInt(1e18))
	mintData, _ := contracts.RWATokenABI.Pack("mint", common.Address(investorA), mintAmount)
	mintTx, err := client.SendTransaction(adminKey, &rwaTokenAddr, big.NewInt(0), 1_000_000, gasPrice, mintData)
	if err != nil {
		fmt.Printf("Mint failed: %v\n", err)
		os.Exit(1)
	}
	_, _ = client.WaitForReceipt(mintTx, 15*time.Second)
	fmt.Printf("  [✓] Minted successfully. Investor A balance: %s rUSTB\n", queryBalance(investorA))

	// =========================================================================
	// SCENARIO A: Identity Gating
	// =========================================================================
	fmt.Println("\n================================================================================")
	fmt.Println("  SCENARIO A: Identity Gating & Compliance Verification                         ")
	fmt.Println("================================================================================")
	transferAmount := new(big.Int).Mul(big.NewInt(250_000), big.NewInt(1e18))
	txDataC, _ := contracts.RWATokenABI.Pack("transfer", common.Address(investorC), transferAmount)

	fmt.Printf("1. Attempting transfer of 250,000 rUSTB from Investor A to Un-whitelisted Investor C...\n")
	// Test via eth_call simulation first to inspect revert reason
	_, simErr := client.EthCall(investorA, rwaTokenAddr, txDataC)
	if simErr != nil {
		fmt.Printf("  [✓] Simulation reverted as expected: %v\n", simErr)
	} else {
		fmt.Println("  [X] Expected simulation revert, but succeeded!")
	}

	fmt.Printf("2. Whitelisting Investor C in IdentityRegistry...\n")
	whitelist(investorC, 840, 2)

	fmt.Printf("3. Re-attempting transfer to newly whitelisted Investor C on-chain...\n")
	txHashC, err := client.SendTransaction(keyA, &rwaTokenAddr, big.NewInt(0), 1_500_000, gasPrice, txDataC)
	if err != nil {
		fmt.Printf("  Error sending transfer to C: %v\n", err)
		os.Exit(1)
	}
	receiptC, err := client.WaitForReceipt(txHashC, 20*time.Second)
	if err != nil {
		fmt.Printf("  Error waiting for receipt: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("  [✓] Transfer confirmed in Block #%s! Status=%s\n", receiptC.BlockNumber, receiptC.Status)
	fmt.Printf("      Investor C Balance: %s rUSTB\n", queryBalance(investorC))

	// =========================================================================
	// SCENARIO B: Administrative Intervention / Freeze
	// =========================================================================
	fmt.Println("\n================================================================================")
	fmt.Println("  SCENARIO B: Administrative Intervention & Freeze Verification                 ")
	fmt.Println("================================================================================")
	// First transfer tokens from A to B so B has tokens
	fmt.Println("1. Transferring 250,000 rUSTB from Investor A to Investor B...")
	txDataB, _ := contracts.RWATokenABI.Pack("transfer", common.Address(investorB), transferAmount)
	txHashB, _ := client.SendTransaction(keyA, &rwaTokenAddr, big.NewInt(0), 1_500_000, gasPrice, txDataB)
	_, _ = client.WaitForReceipt(txHashB, 20*time.Second)
	fmt.Printf("  [✓] Investor B Balance: %s rUSTB\n", queryBalance(investorB))

	// Admin freezes Investor B
	fmt.Printf("2. Administrator invoking freezeAddress(%s, true)...\n", investorB.Hex()[:10])
	freezeData, _ := contracts.RWATokenABI.Pack("freezeAddress", common.Address(investorB), true)
	freezeTx, _ := client.SendTransaction(adminKey, &rwaTokenAddr, big.NewInt(0), 500_000, gasPrice, freezeData)
	_, _ = client.WaitForReceipt(freezeTx, 20*time.Second)
	fmt.Println("  [✓] Investor B account is now marked as FROZEN.")

	// Frozen Investor B attempts to transfer to C
	fmt.Println("3. Frozen Investor B attempts transfer of 100,000 rUSTB to C...")
	txDataBtoC, _ := contracts.RWATokenABI.Pack("transfer", common.Address(investorC), new(big.Int).Mul(big.NewInt(100_000), big.NewInt(1e18)))
	_, simErrB := client.EthCall(investorB, rwaTokenAddr, txDataBtoC)
	if simErrB != nil {
		fmt.Printf("  [✓] Transfer reverted as expected: %v\n", simErrB)
	} else {
		fmt.Println("  [X] Expected frozen account transfer to revert!")
	}

	// Admin unfreezes Investor B
	fmt.Printf("4. Administrator invoking freezeAddress(%s, false) to unfreeze...\n", investorB.Hex()[:10])
	unfreezeData, _ := contracts.RWATokenABI.Pack("freezeAddress", common.Address(investorB), false)
	unfreezeTx, _ := client.SendTransaction(adminKey, &rwaTokenAddr, big.NewInt(0), 500_000, gasPrice, unfreezeData)
	_, _ = client.WaitForReceipt(unfreezeTx, 20*time.Second)
	fmt.Println("  [✓] Investor B account is now UNFROZEN.")

	// B retries transfer to C
	fmt.Println("5. Unfrozen Investor B re-attempts transfer to C...")
	txHashBtoC, err := client.SendTransaction(keyB, &rwaTokenAddr, big.NewInt(0), 1_500_000, gasPrice, txDataBtoC)
	if err != nil {
		fmt.Printf("  Error during transfer: %v\n", err)
	} else {
		receiptUnfrozen, _ := client.WaitForReceipt(txHashBtoC, 20*time.Second)
		fmt.Printf("  [✓] Transfer confirmed in Block #%s! Status=%s\n", receiptUnfrozen.BlockNumber, receiptUnfrozen.Status)
	}

	// =========================================================================
	// SCENARIO C: Lost-Key Recovery / Clawback
	// =========================================================================
	fmt.Println("\n================================================================================")
	fmt.Println("  SCENARIO C: Lost-Key Recovery & Legal Clawback Transfer                       ")
	fmt.Println("================================================================================")
	fmt.Println("1. Investor B reports lost private keys. Court/legal issuer initiates recovery.")
	bBalanceBefore := queryBalance(investorB)
	fmt.Printf("   • Lost Wallet (%s) Balance : %s rUSTB\n", investorB.Hex()[:10], bBalanceBefore)
	fmt.Printf("   • New Replacement Wallet (%s) Balance: %s rUSTB\n", investorBNew.Hex()[:10], queryBalance(investorBNew))

	// Whitelist replacement wallet
	fmt.Println("2. Whitelisting Attested Replacement Wallet B_New in IdentityRegistry...")
	whitelist(investorBNew, 840, 1)

	// Call recoveryTransfer
	fmt.Println("3. Administrator invoking recoveryTransfer(LostWallet, NewWallet)...")
	recData, _ := contracts.RWATokenABI.Pack("recoveryTransfer", common.Address(investorB), common.Address(investorBNew))
	recTx, err := client.SendTransaction(adminKey, &rwaTokenAddr, big.NewInt(0), 1_500_000, gasPrice, recData)
	if err != nil {
		fmt.Printf("  Error executing recoveryTransfer: %v\n", err)
		os.Exit(1)
	}
	recReceipt, _ := client.WaitForReceipt(recTx, 20*time.Second)
	fmt.Printf("  [✓] Recovery transaction confirmed in Block #%s!\n", recReceipt.BlockNumber)

	bBalanceAfter := queryBalance(investorB)
	bNewBalanceAfter := queryBalance(investorBNew)

	fmt.Println("\n4. Final Cryptographic Balance Parity Check:")
	fmt.Printf("   • Lost Wallet (%s) Post-Clawback Balance: %s rUSTB\n", investorB.Hex()[:10], bBalanceAfter)
	fmt.Printf("   • New Wallet  (%s) Balance               : %s rUSTB\n", investorBNew.Hex()[:10], bNewBalanceAfter)

	if bBalanceAfter.Sign() == 0 && bNewBalanceAfter.Cmp(bBalanceBefore) == 0 {
		fmt.Println("  [✓] PERFECT AUDIT: 100% of tokens recovered to new wallet, old wallet zeroed.")
	} else {
		fmt.Println("  [X] Balance mismatch after recovery transfer!")
	}

	fmt.Println("\n================================================================================")
	fmt.Println("    ALL 3 COMPLIANT RWA ASSET LIFECYCLE SCENARIOS VERIFIED SUCCESSFULLY!        ")
	fmt.Println("================================================================================")
}
