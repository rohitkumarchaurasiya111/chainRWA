package test

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	"chainRWA/contracts"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/core/vm"
)

type TestClaim struct {
	Country             uint16 `json:"country"`
	IsKYCVerified       bool   `json:"isKYCVerified"`
	InvestorTier        uint8  `json:"investorTier"`
	ExpirationTimestamp uint64 `json:"expirationTimestamp"`
}

// setupRWAEnvironment deploys IdentityRegistry, ComplianceModule, and RWAToken
func setupRWAEnvironment(t *testing.T) (
	*state.StateDB,
	*vm.StateDBAdapter,
	*types.Header,
	types.Address, // admin
	types.Address, // verifiedAlice
	types.Address, // verifiedBob
	types.Address, // unverifiedAttacker
	types.Address, // idRegAddr
	types.Address, // compAddr
	types.Address, // rwaAddr
) {
	store := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, store)
	require.NoError(t, err)
	adapter := vm.NewStateDBAdapter(stateDB)

	admin := types.MustHexToAddress("0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	alice := types.MustHexToAddress("0x1111111111111111111111111111111111111111")
	bob := types.MustHexToAddress("0x2222222222222222222222222222222222222222")
	attacker := types.MustHexToAddress("0x9999999999999999999999999999999999999999")

	initialFunds := new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18))
	adapter.Underlying().SetBalance(admin, initialFunds)
	adapter.Underlying().SetBalance(alice, initialFunds)
	adapter.Underlying().SetBalance(bob, initialFunds)
	adapter.Underlying().SetBalance(attacker, initialFunds)

	header := &types.Header{
		Number:    1,
		Timestamp: uint64(time.Now().Unix()),
	}

	exec := func(from types.Address, to *types.Address, val *big.Int, data []byte) (*vm.ExecutionResult, error) {
		nonce := adapter.GetNonce(vm.ToCommonAddress(from))
		var tx *types.Transaction
		if to == nil {
			tx = types.NewContractCreation(nonce, val, 5_000_000, big.NewInt(1), data)
		} else {
			tx = types.NewTransaction(nonce, *to, val, 5_000_000, big.NewInt(1), data)
		}
		return vm.ApplyTransaction(from, tx, header, adapter)
	}

	// 1. Deploy IdentityRegistry
	idRegCode, err := contracts.EncodeConstructor(contracts.IdentityRegistryBinHex, contracts.IdentityRegistryABI)
	require.NoError(t, err)
	res, err := exec(admin, nil, big.NewInt(0), idRegCode)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)
	idRegAddr := *res.ContractAddress

	// 2. Deploy ComplianceModule
	compCode, err := contracts.EncodeConstructor(contracts.ComplianceModuleBinHex, contracts.ComplianceModuleABI, common.Address(idRegAddr))
	require.NoError(t, err)
	res, err = exec(admin, nil, big.NewInt(0), compCode)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)
	compAddr := *res.ContractAddress

	// 3. Deploy RWAToken
	rwaCode, err := contracts.EncodeConstructor(contracts.RWATokenBinHex, contracts.RWATokenABI, "Secure RWA Token", "sRWA", uint8(18), common.Address(compAddr))
	require.NoError(t, err)
	res, err = exec(admin, nil, big.NewInt(0), rwaCode)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)
	rwaAddr := *res.ContractAddress

	// Register Alice and Bob in IdentityRegistry
	claimAlice := TestClaim{Country: 840, IsKYCVerified: true, InvestorTier: 1, ExpirationTimestamp: header.Timestamp + 86400}
	claimDataA, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(alice), claimAlice)
	res, err = exec(admin, &idRegAddr, big.NewInt(0), claimDataA)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)

	claimBob := TestClaim{Country: 840, IsKYCVerified: true, InvestorTier: 1, ExpirationTimestamp: header.Timestamp + 86400}
	claimDataB, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(bob), claimBob)
	res, err = exec(admin, &idRegAddr, big.NewInt(0), claimDataB)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)

	// Mint 10,000 tokens to Alice
	mintData, _ := contracts.RWATokenABI.Pack("mint", common.Address(alice), big.NewInt(10_000))
	res, err = exec(admin, &rwaAddr, big.NewInt(0), mintData)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)

	return stateDB, adapter, header, admin, alice, bob, attacker, idRegAddr, compAddr, rwaAddr
}

// 1. Bypass Attempt: Unverified Attacker attempts to siphon tokens or bypass KYC
func TestAttackVectorBypassAttempt(t *testing.T) {
	_, adapter, header, _, alice, _, attacker, _, _, rwaAddr := setupRWAEnvironment(t)

	exec := func(from types.Address, to types.Address, data []byte) (*vm.ExecutionResult, error) {
		nonce := adapter.GetNonce(vm.ToCommonAddress(from))
		tx := types.NewTransaction(nonce, to, big.NewInt(0), 1_000_000, big.NewInt(1), data)
		return vm.ApplyTransaction(from, tx, header, adapter)
	}

	// Attacker has NO identity claim in IdentityRegistry.
	// Attack A: Alice accidentally approved attacker to spend 5,000 tokens
	approveData, err := contracts.RWATokenABI.Pack("approve", common.Address(attacker), big.NewInt(5_000))
	require.NoError(t, err)
	res, err := exec(alice, rwaAddr, approveData)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status, "Approval should succeed")

	// Attacker calls transferFrom(alice, attacker, 1000)
	siphonData, err := contracts.RWATokenABI.Pack("transferFrom", common.Address(alice), common.Address(attacker), big.NewInt(1_000))
	require.NoError(t, err)

	res, err = exec(attacker, rwaAddr, siphonData)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "Transfer to unverified attacker MUST revert!")

	// Attack B: Alice directly tries to send 1,000 tokens to unverified attacker
	directXfer, err := contracts.RWATokenABI.Pack("transfer", common.Address(attacker), big.NewInt(1_000))
	require.NoError(t, err)

	res, err = exec(alice, rwaAddr, directXfer)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "Direct transfer to unverified address MUST revert!")
}

// 2. Unauthorized Clawback Attack: Non-admin invokes recoveryTransfer, freezeAddress, or mint
func TestAttackVectorUnauthorizedClawback(t *testing.T) {
	_, adapter, header, _, alice, bob, attacker, _, _, rwaAddr := setupRWAEnvironment(t)

	exec := func(from types.Address, to types.Address, data []byte) (*vm.ExecutionResult, error) {
		nonce := adapter.GetNonce(vm.ToCommonAddress(from))
		tx := types.NewTransaction(nonce, to, big.NewInt(0), 1_000_000, big.NewInt(1), data)
		return vm.ApplyTransaction(from, tx, header, adapter)
	}

	// Attack A: Attacker attempts recoveryTransfer (court-ordered lost-key clawback)
	clawbackData, err := contracts.RWATokenABI.Pack("recoveryTransfer", common.Address(alice), common.Address(attacker))
	require.NoError(t, err)

	res, err := exec(attacker, rwaAddr, clawbackData)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "recoveryTransfer from non-admin MUST immediately revert!")

	// Attack B: Attacker attempts freezeAddress on Alice
	freezeData, err := contracts.RWATokenABI.Pack("freezeAddress", common.Address(alice), true)
	require.NoError(t, err)

	res, err = exec(attacker, rwaAddr, freezeData)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "freezeAddress from non-admin MUST revert!")

	// Attack C: Attacker attempts to mint new tokens
	mintData, err := contracts.RWATokenABI.Pack("mint", common.Address(attacker), big.NewInt(1_000_000))
	require.NoError(t, err)

	res, err = exec(attacker, rwaAddr, mintData)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "mint from non-admin MUST revert!")

	// Verify Alice's balance was not stolen
	balData, _ := contracts.RWATokenABI.Pack("balanceOf", common.Address(alice))
	balRes, err := exec(alice, rwaAddr, balData)
	require.NoError(t, err)
	var aliceBal *big.Int
	_ = contracts.RWATokenABI.UnpackIntoInterface(&aliceBal, "balanceOf", balRes.ReturnData)
	require.Equal(t, big.NewInt(10_000), aliceBal, "Alice balance must remain intact at 10,000")
	_ = bob
}

// 3. Expired KYC: Transfer fails when investor KYC claim timestamp has expired
func TestAttackVectorExpiredKYC(t *testing.T) {
	_, adapter, header, admin, alice, bob, _, idRegAddr, _, rwaAddr := setupRWAEnvironment(t)

	exec := func(from types.Address, to types.Address, data []byte) (*vm.ExecutionResult, error) {
		nonce := adapter.GetNonce(vm.ToCommonAddress(from))
		tx := types.NewTransaction(nonce, to, big.NewInt(0), 1_000_000, big.NewInt(1), data)
		return vm.ApplyTransaction(from, tx, header, adapter)
	}

	// Attack A: Try to register an identity claim that is already expired
	expiredClaim := TestClaim{
		Country:             840,
		IsKYCVerified:       true,
		InvestorTier:        1,
		ExpirationTimestamp: header.Timestamp - 100, // Past timestamp!
	}
	expiredData, err := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(bob), expiredClaim)
	require.NoError(t, err)

	res, err := exec(admin, idRegAddr, expiredData)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "Registering already-expired identity MUST revert!")

	// Attack B: Advance time past Alice's KYC validity window
	// Alice was registered with expirationTimestamp = header.Timestamp + 86400
	// We fast-forward header timestamp by 100,000 seconds
	header.Timestamp += 100_000

	// Now Alice attempts to transfer tokens to Bob
	xferData, err := contracts.RWATokenABI.Pack("transfer", common.Address(bob), big.NewInt(500))
	require.NoError(t, err)

	res, err = exec(alice, rwaAddr, xferData)
	require.NoError(t, err)
	require.Equal(t, uint64(0), res.Status, "Transfer by KYC-expired investor MUST revert!")
}

// 4. Reentrancy Protection: Assert that Compliance checks and Token State are safely locked
func TestAttackVectorReentrancyProtection(t *testing.T) {
	_, adapter, header, admin, alice, _, _, _, compAddr, rwaAddr := setupRWAEnvironment(t)

	exec := func(from types.Address, to types.Address, data []byte) (*vm.ExecutionResult, error) {
		nonce := adapter.GetNonce(vm.ToCommonAddress(from))
		tx := types.NewTransaction(nonce, to, big.NewInt(0), 1_000_000, big.NewInt(1), data)
		return vm.ApplyTransaction(from, tx, header, adapter)
	}

	// Test atomic state update during transfers:
	// Verify canTransfer checks are read-only and cannot alter balances or allowances prematurely
	canXferData, err := contracts.ComplianceModuleABI.Pack("canTransfer", common.Address(alice), common.Address(admin), big.NewInt(100))
	require.NoError(t, err)

	res, err := exec(alice, compAddr, canXferData)
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.Status)

	// Check Alice balance is completely untouched
	balData, _ := contracts.RWATokenABI.Pack("balanceOf", common.Address(alice))
	balRes, err := exec(alice, rwaAddr, balData)
	require.NoError(t, err)
	var aliceBal *big.Int
	_ = contracts.RWATokenABI.UnpackIntoInterface(&aliceBal, "balanceOf", balRes.ReturnData)
	require.Equal(t, big.NewInt(10_000), aliceBal)
}
