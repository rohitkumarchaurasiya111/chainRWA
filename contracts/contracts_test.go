package contracts_test

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"chainRWA/contracts"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/core/vm"
)

type InvestorClaim struct {
	Country             uint16 `json:"country"`
	IsKYCVerified       bool   `json:"isKYCVerified"`
	InvestorTier        uint8  `json:"investorTier"`
	ExpirationTimestamp uint64 `json:"expirationTimestamp"`
}

func TestRWAContractsEVM(t *testing.T) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}
	adapter := vm.NewStateDBAdapter(stateDB)

	admin := types.MustHexToAddress("0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	investorA := types.MustHexToAddress("0x1111111111111111111111111111111111111111")
	investorB := types.MustHexToAddress("0x2222222222222222222222222222222222222222")
	investorC := types.MustHexToAddress("0x3333333333333333333333333333333333333333")

	// Fund admin and investors
	adapter.Underlying().SetBalance(admin, new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18)))
	adapter.Underlying().SetBalance(investorA, new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18)))
	adapter.Underlying().SetBalance(investorB, new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18)))
	adapter.Underlying().SetBalance(investorC, new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18)))

	header := &types.Header{
		Number:    1,
		Timestamp: uint64(time.Now().Unix()),
	}

	exec := func(from types.Address, to *types.Address, value *big.Int, data []byte) (*vm.ExecutionResult, error) {
		nonce := adapter.GetNonce(vm.ToCommonAddress(from))
		var tx *types.Transaction
		if to == nil {
			tx = types.NewContractCreation(nonce, value, 5_000_000, big.NewInt(1_000_000_000), data)
		} else {
			tx = types.NewTransaction(nonce, *to, value, 5_000_000, big.NewInt(1_000_000_000), data)
		}
		return vm.ApplyTransaction(from, tx, header, adapter)
	}

	// 1. Deploy IdentityRegistry
	idRegCode, err := contracts.EncodeConstructor(contracts.IdentityRegistryBinHex, contracts.IdentityRegistryABI)
	if err != nil {
		t.Fatalf("encode id registry deploy failed: %v", err)
	}
	res, err := exec(admin, nil, big.NewInt(0), idRegCode)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to deploy IdentityRegistry: err=%v, res=%+v", err, res)
	}
	idRegistryAddr := *res.ContractAddress

	// 2. Deploy ComplianceModule with IdentityRegistry address
	compCode, err := contracts.EncodeConstructor(
		contracts.ComplianceModuleBinHex,
		contracts.ComplianceModuleABI,
		common.Address(idRegistryAddr),
	)
	if err != nil {
		t.Fatalf("encode compliance deploy failed: %v", err)
	}
	res, err = exec(admin, nil, big.NewInt(0), compCode)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to deploy ComplianceModule: err=%v, res=%+v", err, res)
	}
	complianceAddr := *res.ContractAddress

	// 3. Deploy RWAToken with ComplianceModule address
	rwaCode, err := contracts.EncodeConstructor(
		contracts.RWATokenBinHex,
		contracts.RWATokenABI,
		"US Treasury Bond RWA",
		"rUSTB",
		uint8(18),
		common.Address(complianceAddr),
	)
	if err != nil {
		t.Fatalf("encode rwa deploy failed: %v", err)
	}
	res, err = exec(admin, nil, big.NewInt(0), rwaCode)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to deploy RWAToken: err=%v, res=%+v", err, res)
	}
	rwaTokenAddr := *res.ContractAddress

	queryBalance := func(addr types.Address) *big.Int {
		balData, _ := contracts.RWATokenABI.Pack("balanceOf", common.Address(addr))
		simNonce := adapter.GetNonce(common.Address{})
		simTx := types.NewTransaction(simNonce, rwaTokenAddr, big.NewInt(0), 500_000, big.NewInt(0), balData)
		simRes, err := vm.ApplyTransaction(types.Address{}, simTx, header, adapter)
		if err != nil || simRes == nil || len(simRes.ReturnData) == 0 {
			return big.NewInt(0)
		}
		var bal *big.Int
		_ = contracts.RWATokenABI.UnpackIntoInterface(&bal, "balanceOf", simRes.ReturnData)
		if bal == nil {
			return big.NewInt(0)
		}
		return bal
	}

	// 4. Whitelist Investor A and Investor B in IdentityRegistry
	now := uint64(time.Now().Unix())
	claimA := InvestorClaim{
		Country:             840, // USA
		IsKYCVerified:       true,
		InvestorTier:        2, // Accredited
		ExpirationTimestamp: now + 86400*365,
	}
	dataA, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(investorA), claimA)
	res, err = exec(admin, &idRegistryAddr, big.NewInt(0), dataA)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to register identity A: %v", err)
	}

	claimB := InvestorClaim{
		Country:             840,
		IsKYCVerified:       true,
		InvestorTier:        1,
		ExpirationTimestamp: now + 86400*365,
	}
	dataB, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(investorB), claimB)
	res, err = exec(admin, &idRegistryAddr, big.NewInt(0), dataB)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to register identity B: %v", err)
	}

	// 5. Mint 1,000,000 tokens to Investor A
	mintAmount := new(big.Int).Mul(big.NewInt(1_000_000), big.NewInt(1e18))
	mintData, _ := contracts.RWATokenABI.Pack("mint", common.Address(investorA), mintAmount)
	res, err = exec(admin, &rwaTokenAddr, big.NewInt(0), mintData)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to mint tokens to A: %v", err)
	}

	// Verify Investor A balance
	if b := queryBalance(investorA); b.Cmp(mintAmount) != 0 {
		t.Fatalf("expected balance %s, got %s", mintAmount, b)
	}

	// SCENARIO A: Identity Gating
	// Investor A tries to transfer to un-whitelisted Investor C -> MUST REVERT
	transferAmount := new(big.Int).Mul(big.NewInt(250_000), big.NewInt(1e18))
	txTransferC, _ := contracts.RWATokenABI.Pack("transfer", common.Address(investorC), transferAmount)
	res, _ = exec(investorA, &rwaTokenAddr, big.NewInt(0), txTransferC)
	if res.Status != 0 {
		t.Fatalf("expected transfer to un-whitelisted investor C to fail, but succeeded")
	}

	// Whitelist Investor C
	claimC := InvestorClaim{
		Country:             840,
		IsKYCVerified:       true,
		InvestorTier:        2,
		ExpirationTimestamp: now + 86400*365,
	}
	dataC, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(investorC), claimC)
	res, err = exec(admin, &idRegistryAddr, big.NewInt(0), dataC)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to whitelist C: %v", err)
	}

	// Re-attempt transfer to Investor C -> MUST SUCCEED
	res, err = exec(investorA, &rwaTokenAddr, big.NewInt(0), txTransferC)
	if err != nil || res.Status != 1 {
		t.Fatalf("transfer to whitelisted C failed: %v", err)
	}

	if b := queryBalance(investorC); b.Cmp(transferAmount) != 0 {
		t.Fatalf("expected investor C balance %s, got %s", transferAmount, b)
	}

	// SCENARIO B: Address Freeze & Unfreeze
	// Transfer from A to B
	txTransferB, _ := contracts.RWATokenABI.Pack("transfer", common.Address(investorB), transferAmount)
	res, err = exec(investorA, &rwaTokenAddr, big.NewInt(0), txTransferB)
	if err != nil || res.Status != 1 {
		t.Fatalf("transfer to B failed: %v", err)
	}

	// Freeze Investor B
	freezeBData, _ := contracts.RWATokenABI.Pack("freezeAddress", common.Address(investorB), true)
	res, _ = exec(admin, &rwaTokenAddr, big.NewInt(0), freezeBData)
	if res.Status != 1 {
		t.Fatalf("freeze B failed")
	}

	// B attempts to transfer to C while frozen -> MUST REVERT
	res, _ = exec(investorB, &rwaTokenAddr, big.NewInt(0), txTransferC)
	if res.Status != 0 {
		t.Fatalf("expected frozen address B transfer to revert, but succeeded")
	}

	// Unfreeze Investor B
	unfreezeBData, _ := contracts.RWATokenABI.Pack("freezeAddress", common.Address(investorB), false)
	res, _ = exec(admin, &rwaTokenAddr, big.NewInt(0), unfreezeBData)
	if res.Status != 1 {
		t.Fatalf("unfreeze B failed")
	}

	// B transfers 100,000 to C after unfreeze -> MUST SUCCEED
	txBtoC, _ := contracts.RWATokenABI.Pack("transfer", common.Address(investorC), new(big.Int).Mul(big.NewInt(100_000), big.NewInt(1e18)))
	res, err = exec(investorB, &rwaTokenAddr, big.NewInt(0), txBtoC)
	if err != nil || res.Status != 1 {
		t.Fatalf("transfer after unfreeze failed: %v", err)
	}

	// SCENARIO C: Lost-Key Recovery / Clawback
	// Investor B loses their key. Legal recovery transfer from B to B_New
	investorBNew := types.MustHexToAddress("0x4444444444444444444444444444444444444444")
	// Whitelist B_New
	claimBNew := InvestorClaim{
		Country:             840,
		IsKYCVerified:       true,
		InvestorTier:        1,
		ExpirationTimestamp: now + 86400*365,
	}
	dataBNew, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(investorBNew), claimBNew)
	res, err = exec(admin, &idRegistryAddr, big.NewInt(0), dataBNew)
	if err != nil || res.Status != 1 {
		t.Fatalf("whitelist B_New failed")
	}

	balanceBefore := queryBalance(investorB)
	if balanceBefore.Sign() <= 0 {
		t.Fatalf("expected positive balance before recovery")
	}

	recoveryData, _ := contracts.RWATokenABI.Pack("recoveryTransfer", common.Address(investorB), common.Address(investorBNew))
	res, err = exec(admin, &rwaTokenAddr, big.NewInt(0), recoveryData)
	if err != nil || res.Status != 1 {
		t.Fatalf("recovery transfer failed: %v", err)
	}

	// Check B balance is 0 and B_New has the tokens
	if b := queryBalance(investorB); b.Sign() != 0 {
		t.Fatalf("expected lost wallet balance 0, got %s", b)
	}
	if b := queryBalance(investorBNew); b.Cmp(balanceBefore) != 0 {
		t.Fatalf("expected new wallet balance %s, got %s", balanceBefore, b)
	}

	// =========================================================================
	// SCENARIO D: RWAMarketplace & Dynamic Guardrail Pricing (Secondary Resale)
	// =========================================================================
	treasury := types.MustHexToAddress("0xEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE")
	protocolFeeBps := big.NewInt(50) // 0.5% protocol fee

	marketDeployCode, err := contracts.EncodeConstructor(
		contracts.RWAMarketplaceBinHex,
		contracts.RWAMarketplaceABI,
		common.Address(treasury),
		protocolFeeBps,
	)
	if err != nil {
		t.Fatalf("encode marketplace deploy failed: %v", err)
	}
	res, err = exec(admin, nil, big.NewInt(0), marketDeployCode)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to deploy RWAMarketplace: %v, res=%+v", err, res)
	}
	marketAddr := *res.ContractAddress

	// Whitelist the marketplace contract in the compliance module by whitelisting it in IdentityRegistry
	claimMarket := InvestorClaim{
		Country:             840,
		IsKYCVerified:       true,
		InvestorTier:        2,
		ExpirationTimestamp: now + 86400*365,
	}
	dataMarketKyc, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(marketAddr), claimMarket)
	res, err = exec(admin, &idRegistryAddr, big.NewInt(0), dataMarketKyc)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to whitelist marketplace contract: %v", err)
	}

	// 1. Register Asset: Par Value = $100 (100 * 1e18), Yield = 18.00% (1800 bps)
	parValue := new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18))
	yieldBps := big.NewInt(1800)
	docHash := "QmRWAIndentureUS78495BondProspectusHash2026"

	regData, _ := contracts.RWAMarketplaceABI.Pack("registerAsset", common.Address(rwaTokenAddr), parValue, yieldBps, docHash)
	res, err = exec(admin, &marketAddr, big.NewInt(0), regData)
	if err != nil || res.Status != 1 {
		t.Fatalf("failed to register asset in marketplace: %v", err)
	}

	// 2. Query Fair Value & Pricing Corridor
	// Right after issuance: Fair Value = 100 * 1e18
	// Floor (-10%) = 90 * 1e18
	// Ceiling (+5%) = 105 * 1e18
	fairValData, _ := contracts.RWAMarketplaceABI.Pack("getFairValue", common.Address(rwaTokenAddr))
	res, err = exec(investorA, &marketAddr, big.NewInt(0), fairValData)
	if err != nil || res.Status != 1 {
		t.Fatalf("getFairValue call failed: %v", err)
	}
	var fv *big.Int
	_ = contracts.RWAMarketplaceABI.UnpackIntoInterface(&fv, "getFairValue", res.ReturnData)
	if fv.Cmp(parValue) != 0 {
		t.Fatalf("expected fair value %s, got %s", parValue, fv)
	}

	corridorData, _ := contracts.RWAMarketplaceABI.Pack("getPriceCorridor", common.Address(rwaTokenAddr))
	res, err = exec(investorA, &marketAddr, big.NewInt(0), corridorData)
	if err != nil || res.Status != 1 {
		t.Fatalf("getPriceCorridor call failed: %v", err)
	}
	corridorResult, err := contracts.RWAMarketplaceABI.Unpack("getPriceCorridor", res.ReturnData)
	if err != nil || len(corridorResult) != 3 {
		t.Fatalf("unpack corridor failed: %v", err)
	}
	floorLimit := corridorResult[0].(*big.Int)
	ceilingLimit := corridorResult[1].(*big.Int)

	expectedFloor := new(big.Int).Mul(big.NewInt(90), big.NewInt(1e18))
	expectedCeiling := new(big.Int).Mul(big.NewInt(105), big.NewInt(1e18))
	if floorLimit.Cmp(expectedFloor) != 0 || ceilingLimit.Cmp(expectedCeiling) != 0 {
		t.Fatalf("expected corridor [%s, %s], got [%s, %s]", expectedFloor, expectedCeiling, floorLimit, ceilingLimit)
	}

	// 3. Test Pricing Corridor Guardrails (Circuit Breakers)
	sharesToList := new(big.Int).Mul(big.NewInt(10), big.NewInt(1e18)) // 10 shares

	// Approve marketplace to escrow tokens
	approveData, _ := contracts.RWATokenABI.Pack("approve", common.Address(marketAddr), new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18)))
	res, err = exec(investorA, &rwaTokenAddr, big.NewInt(0), approveData)
	if err != nil || res.Status != 1 {
		t.Fatalf("approve failed: %v", err)
	}

	// 3a. Attempt listing ABOVE ceiling ($106 > $105) -> MUST REVERT
	aboveCeilingPrice := new(big.Int).Mul(big.NewInt(106), big.NewInt(1e18))
	listInvalidHigh, _ := contracts.RWAMarketplaceABI.Pack("listAsset", common.Address(rwaTokenAddr), sharesToList, aboveCeilingPrice)
	res, _ = exec(investorA, &marketAddr, big.NewInt(0), listInvalidHigh)
	if res.Status != 0 {
		t.Fatalf("expected listing above ceiling to revert, but succeeded!")
	}

	// 3b. Attempt listing BELOW floor ($89 < $90) -> MUST REVERT
	belowFloorPrice := new(big.Int).Mul(big.NewInt(89), big.NewInt(1e18))
	listInvalidLow, _ := contracts.RWAMarketplaceABI.Pack("listAsset", common.Address(rwaTokenAddr), sharesToList, belowFloorPrice)
	res, _ = exec(investorA, &marketAddr, big.NewInt(0), listInvalidLow)
	if res.Status != 0 {
		t.Fatalf("expected listing below floor to revert, but succeeded!")
	}

	// 3c. Valid listing within corridor ($102) -> MUST SUCCEED
	validPrice := new(big.Int).Mul(big.NewInt(102), big.NewInt(1e18))
	listValidData, _ := contracts.RWAMarketplaceABI.Pack("listAsset", common.Address(rwaTokenAddr), sharesToList, validPrice)
	res, err = exec(investorA, &marketAddr, big.NewInt(0), listValidData)
	if err != nil || res.Status != 1 {
		t.Fatalf("valid listing failed: %v", err)
	}

	// Check marketplace escrowed the 10 tokens from Investor A
	marketTokenBal := queryBalance(marketAddr)
	if marketTokenBal.Cmp(sharesToList) != 0 {
		t.Fatalf("expected escrow balance %s, got %s", sharesToList, marketTokenBal)
	}

	// 4. Test Purchase by Unverified / Non-KYC Buyer -> MUST REVERT AT EVM COMPLIANCE LEVEL
	unverifiedBuyer := types.MustHexToAddress("0x9999999999999999999999999999999999999999")
	adapter.Underlying().SetBalance(unverifiedBuyer, new(big.Int).Mul(big.NewInt(5000), big.NewInt(1e18)))

	// Gross price = (sharesToList * validPrice) / 1e18 = (10 * 1e18 * 102 * 1e18) / 1e18 = 1020 * 1e18 wei
	grossPrice := new(big.Int).Div(new(big.Int).Mul(sharesToList, validPrice), big.NewInt(1e18))
	// Protocol fee = grossPrice * 50 / 10000 = 5.1 * 1e18
	protocolFee := new(big.Int).Div(new(big.Int).Mul(grossPrice, protocolFeeBps), big.NewInt(10000))
	totalPayment := new(big.Int).Add(grossPrice, protocolFee)

	buyData, _ := contracts.RWAMarketplaceABI.Pack("buyAsset", big.NewInt(0))
	res, _ = exec(unverifiedBuyer, &marketAddr, totalPayment, buyData)
	if res.Status != 0 {
		t.Fatalf("expected unverified buyer purchase to revert due to ERC-3643 compliance, but succeeded!")
	}

	// 5. Test Purchase by Compliant Verified Buyer (Investor C) -> MUST SUCCEED
	// Give Investor C sufficient native CRWA for purchase (needs ~1025.1 * 1e18 wei)
	adapter.Underlying().SetBalance(investorC, new(big.Int).Mul(big.NewInt(5000), big.NewInt(1e18)))

	// Record initial balances before purchase
	investorAInitWei := adapter.Underlying().GetBalance(investorA)
	treasuryInitWei := adapter.Underlying().GetBalance(treasury)
	investorCInitTokens := queryBalance(investorC)

	res, err = exec(investorC, &marketAddr, totalPayment, buyData)
	if err != nil || res.Status != 1 {
		t.Fatalf("compliant buyer purchase failed: %v, res=%+v", err, res)
	}

	// Verify escrowed tokens delivered to Investor C
	investorCFinalTokens := queryBalance(investorC)
	expectedTokensC := new(big.Int).Add(investorCInitTokens, sharesToList)
	if investorCFinalTokens.Cmp(expectedTokensC) != 0 {
		t.Fatalf("expected buyer tokens %s, got %s", expectedTokensC, investorCFinalTokens)
	}

	// Verify seller (Investor A) received net proceeds (grossPrice)
	investorAFinalWei := adapter.Underlying().GetBalance(investorA)
	expectedSellerWei := new(big.Int).Add(investorAInitWei, grossPrice)
	if investorAFinalWei.Cmp(expectedSellerWei) != 0 {
		t.Fatalf("expected seller wei %s, got %s", expectedSellerWei, investorAFinalWei)
	}

	// Verify treasury received protocol fee
	treasuryFinalWei := adapter.Underlying().GetBalance(treasury)
	expectedTreasuryWei := new(big.Int).Add(treasuryInitWei, protocolFee)
	if treasuryFinalWei.Cmp(expectedTreasuryWei) != 0 {
		t.Fatalf("expected treasury wei %s, got %s", expectedTreasuryWei, treasuryFinalWei)
	}
}
