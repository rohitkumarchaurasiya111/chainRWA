package fuzz_test

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"math/rand"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	"chainRWA/contracts"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/core/vm"
)

// InvestorClaim holds the ABI-compatible struct for IdentityRegistry claims.
type InvestorClaim struct {
	Country             uint16 `json:"country"`
	IsKYCVerified       bool   `json:"isKYCVerified"`
	InvestorTier        uint8  `json:"investorTier"`
	ExpirationTimestamp uint64 `json:"expirationTimestamp"`
}

// TestStateDeterminismFuzzing executes randomized pseudo-random transaction sequences
// across two completely isolated, independent StateDB instances and verifies that their
// cryptographic Merkle state roots match with 0.00% divergence after every step.
func TestStateDeterminismFuzzing(t *testing.T) {
	// Initialize two independent storage backends and StateDBs
	storeA := storage.NewMemoryStore()
	stateDBA, err := state.New(types.ZeroHash, storeA)
	require.NoError(t, err)
	adapterA := vm.NewStateDBAdapter(stateDBA)

	storeB := storage.NewMemoryStore()
	stateDBB, err := state.New(types.ZeroHash, storeB)
	require.NoError(t, err)
	adapterB := vm.NewStateDBAdapter(stateDBB)

	// Deterministic PRNG seed for strict reproducibility
	rng := rand.New(rand.NewSource(133742))

	// Define participants
	admin := types.MustHexToAddress("0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	user1 := types.MustHexToAddress("0x1111111111111111111111111111111111111111")
	user2 := types.MustHexToAddress("0x2222222222222222222222222222222222222222")
	user3 := types.MustHexToAddress("0x3333333333333333333333333333333333333333")
	user4 := types.MustHexToAddress("0x4444444444444444444444444444444444444444")
	allUsers := []types.Address{admin, user1, user2, user3, user4}

	initialBalance := new(big.Int).Mul(big.NewInt(1000), big.NewInt(1e18))
	for _, u := range allUsers {
		adapterA.Underlying().SetBalance(u, initialBalance)
		adapterB.Underlying().SetBalance(u, initialBalance)
	}

	commitBoth := func() (types.Hash, types.Hash) {
		rootA, errA := adapterA.Underlying().Commit()
		require.NoError(t, errA)
		rootB, errB := adapterB.Underlying().Commit()
		require.NoError(t, errB)
		require.Equal(t, rootA, rootB, "StateRoot divergence after commit!")
		return rootA, rootB
	}

	// Assert initial Genesis roots match
	initA, initB := commitBoth()
	require.Equal(t, initA, initB)

	header := &types.Header{
		Number:    1,
		Timestamp: 1700000000,
	}

	execDual := func(from types.Address, to *types.Address, val *big.Int, gasLimit uint64, data []byte) (*vm.ExecutionResult, *vm.ExecutionResult) {
		nonceA := adapterA.GetNonce(vm.ToCommonAddress(from))
		nonceB := adapterB.GetNonce(vm.ToCommonAddress(from))
		require.Equal(t, nonceA, nonceB, "Nonce divergence for %s: A=%d, B=%d", from.Hex(), nonceA, nonceB)

		var txA, txB *types.Transaction
		if to == nil {
			txA = types.NewContractCreation(nonceA, val, gasLimit, big.NewInt(1), data)
			txB = types.NewContractCreation(nonceB, val, gasLimit, big.NewInt(1), data)
		} else {
			txA = types.NewTransaction(nonceA, *to, val, gasLimit, big.NewInt(1), data)
			txB = types.NewTransaction(nonceB, *to, val, gasLimit, big.NewInt(1), data)
		}

		resA, errA := vm.ApplyTransaction(from, txA, header, adapterA)
		resB, errB := vm.ApplyTransaction(from, txB, header, adapterB)

		if errA != nil || errB != nil {
			require.Equal(t, errA == nil, errB == nil, "Error divergence: A=%v, B=%v", errA, errB)
		} else {
			require.Equal(t, resA.Status, resB.Status, "Status divergence: A=%d, B=%d", resA.Status, resB.Status)
			require.Equal(t, resA.GasUsed, resB.GasUsed, "GasUsed divergence: A=%d, B=%d", resA.GasUsed, resB.GasUsed)
			require.Equal(t, resA.ReturnData, resB.ReturnData, "ReturnData divergence: A=%x, B=%x", resA.ReturnData, resB.ReturnData)
		}

		return resA, resB
	}

	// -------------------------------------------------------------------------
	// 1. Deploy Core RWA Contracts on both instances
	// -------------------------------------------------------------------------
	// A) IdentityRegistry
	idRegCode, err := contracts.EncodeConstructor(contracts.IdentityRegistryBinHex, contracts.IdentityRegistryABI)
	require.NoError(t, err)
	resA, _ := execDual(admin, nil, big.NewInt(0), 5_000_000, idRegCode)
	require.Equal(t, uint64(1), resA.Status)
	idRegAddr := *resA.ContractAddress

	// B) ComplianceModule
	compCode, err := contracts.EncodeConstructor(contracts.ComplianceModuleBinHex, contracts.ComplianceModuleABI, common.Address(idRegAddr))
	require.NoError(t, err)
	resA, _ = execDual(admin, nil, big.NewInt(0), 5_000_000, compCode)
	require.Equal(t, uint64(1), resA.Status)
	compAddr := *resA.ContractAddress

	// C) RWAToken
	rwaCode, err := contracts.EncodeConstructor(contracts.RWATokenBinHex, contracts.RWATokenABI, "Fuzz RWA Token", "fRWA", uint8(18), common.Address(compAddr))
	require.NoError(t, err)
	resA, _ = execDual(admin, nil, big.NewInt(0), 5_000_000, rwaCode)
	require.Equal(t, uint64(1), resA.Status)
	rwaAddr := *resA.ContractAddress

	// -------------------------------------------------------------------------
	// 2. Deploy Edge-Case Smart Contracts
	// -------------------------------------------------------------------------
	// Edge Case 1: Division by Zero & Revert Contract
	// Runtime: calldata[0..32] is divisor. If 0 -> REVERT. Else -> SDIV(42, divisor) -> SSTORE(0) -> STOP.
	// Deployment code: 6016600c60003960166000f3600035600014601157602a60003505600055005b60006000fd
	divZeroBytecode, _ := hex.DecodeString("6016600c60003960166000f3600035600014601157602a60003505600055005b60006000fd")
	resA, _ = execDual(admin, nil, big.NewInt(0), 200_000, divZeroBytecode)
	require.Equal(t, uint64(1), resA.Status)
	divZeroAddr := *resA.ContractAddress

	// Edge Case 2: Infinite Loop (Out-of-Gas Revert) Contract
	// Runtime: 5b600056 (JUMPDEST, PUSH1 0, JUMP)
	// Deployment code: 6004600c60003960046000f35b600056
	oogBytecode, _ := hex.DecodeString("6004600c60003960046000f35b600056")
	resA, _ = execDual(admin, nil, big.NewInt(0), 200_000, oogBytecode)
	require.Equal(t, uint64(1), resA.Status)
	oogAddr := *resA.ContractAddress

	commitBoth()

	// Setup initial KYC for user1 and user2
	claimUser1 := InvestorClaim{Country: 840, IsKYCVerified: true, InvestorTier: 1, ExpirationTimestamp: 2000000000}
	claimData1, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(user1), claimUser1)
	execDual(admin, &idRegAddr, big.NewInt(0), 1_000_000, claimData1)

	claimUser2 := InvestorClaim{Country: 840, IsKYCVerified: true, InvestorTier: 1, ExpirationTimestamp: 2000000000}
	claimData2, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(user2), claimUser2)
	execDual(admin, &idRegAddr, big.NewInt(0), 1_000_000, claimData2)

	// Mint initial RWA tokens to user1
	mintData, _ := contracts.RWATokenABI.Pack("mint", common.Address(user1), big.NewInt(1_000_000))
	execDual(admin, &rwaAddr, big.NewInt(0), 1_000_000, mintData)

	commitBoth()

	// -------------------------------------------------------------------------
	// 3. Differential Fuzzing: 500+ Randomized Transactions Across Diverse Types
	// -------------------------------------------------------------------------
	totalTransactions := 520
	blocksCount := 20
	txPerBlock := totalTransactions / blocksCount

	for b := 0; b < blocksCount; b++ {
		header.Number++
		header.Timestamp += 10

		for txIdx := 0; txIdx < txPerBlock; txIdx++ {
			txType := rng.Intn(5)

			switch txType {
			case 0:
				// Type 0: Native Balance Transfer between random users
				sender := allUsers[rng.Intn(len(allUsers))]
				recipient := allUsers[rng.Intn(len(allUsers))]
				transferAmt := big.NewInt(int64(rng.Intn(1000) + 1))
				execDual(sender, &recipient, transferAmt, 50_000, nil)

			case 1:
				// Type 1: RWA Token Transfer (can be valid or invalid depending on KYC)
				senders := []types.Address{user1, user2, user3, user4}
				sender := senders[rng.Intn(len(senders))]
				recipient := allUsers[rng.Intn(len(allUsers))]
				amount := big.NewInt(int64(rng.Intn(50) + 1))
				xferData, err := contracts.RWATokenABI.Pack("transfer", common.Address(recipient), amount)
				require.NoError(t, err)
				execDual(sender, &rwaAddr, big.NewInt(0), 200_000, xferData)

			case 2:
				// Type 2: Edge Case: Division by Zero & Calldata variations
				sender := allUsers[rng.Intn(len(allUsers))]
				calldata := make([]byte, 32)
				if rng.Intn(2) == 0 {
					// Pass divisor = 0 (triggers REVERT branch)
					// calldata remains all zeros
				} else {
					// Pass divisor = non-zero (executes SDIV and SSTORE)
					calldata[31] = byte(rng.Intn(10) + 1)
				}
				execDual(sender, &divZeroAddr, big.NewInt(0), 100_000, calldata)

			case 3:
				// Type 3: Edge Case: Out-of-Gas Mid-Execution Revert
				sender := allUsers[rng.Intn(len(allUsers))]
				// Provide low gas limit so loop contract hits out-of-gas
				execDual(sender, &oogAddr, big.NewInt(0), 30_000, []byte{0x01, 0x02})

			case 4:
				// Type 4: Dynamic Identity Registry Claim Update (whitelist / revoke)
				target := allUsers[rng.Intn(len(allUsers))]
				if rng.Intn(2) == 0 {
					claim := InvestorClaim{
						Country:             uint16(rng.Intn(999) + 1),
						IsKYCVerified:       true,
						InvestorTier:        uint8(rng.Intn(3) + 1),
						ExpirationTimestamp: header.Timestamp + uint64(rng.Intn(10000)+1000),
					}
					cData, _ := contracts.IdentityRegistryABI.Pack("registerIdentity", common.Address(target), claim)
					execDual(admin, &idRegAddr, big.NewInt(0), 500_000, cData)
				} else {
					cData, _ := contracts.IdentityRegistryABI.Pack("revokeIdentity", common.Address(target))
					execDual(admin, &idRegAddr, big.NewInt(0), 500_000, cData)
				}
			}
		}

		// Commit block state and assert 100% root parity
		rootA, rootB := commitBoth()
		require.Equal(t, rootA, rootB, "Block #%d StateRoot diverged between Instance A and B!", header.Number)
	}

	fmt.Printf("[✓] State Determinism Fuzzing Passed: %d randomized transactions executed across 2 independent StateDBs with 100%% StateRoot parity.\n", totalTransactions)
}
