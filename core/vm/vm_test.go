package vm_test

import (
	"encoding/hex"
	"math/big"
	"testing"

	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/core/vm"
)

func TestStateDBAdapterSnapshots(t *testing.T) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}
	adapter := vm.NewStateDBAdapter(stateDB)

	alice := vm.ToCommonAddress(types.MustHexToAddress("0x1111111111111111111111111111111111111111"))
	slot := vm.ToCommonHash(types.BytesToHash([]byte("slot0")))
	val1 := vm.ToCommonHash(types.BytesToHash([]byte("val_one")))
	val2 := vm.ToCommonHash(types.BytesToHash([]byte("val_two")))

	// Set initial state
	adapter.SetState(alice, slot, val1)
	adapter.SetNonce(alice, 10)

	// Take snapshot 0
	snap0 := adapter.Snapshot()

	// Mutate state
	adapter.SetState(alice, slot, val2)
	adapter.SetNonce(alice, 20)

	if adapter.GetState(alice, slot) != val2 {
		t.Fatalf("expected state to be val2")
	}
	if adapter.GetNonce(alice) != 20 {
		t.Fatalf("expected nonce to be 20")
	}

	// Revert to snapshot 0
	adapter.RevertToSnapshot(snap0)

	if adapter.GetState(alice, slot) != val1 {
		t.Fatalf("expected state to revert to val1, got: %s", adapter.GetState(alice, slot).Hex())
	}
	if adapter.GetNonce(alice) != 10 {
		t.Fatalf("expected nonce to revert to 10, got: %d", adapter.GetNonce(alice))
	}
}

func TestEVMContractDeploymentAndExecution(t *testing.T) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}
	adapter := vm.NewStateDBAdapter(stateDB)

	sender := types.MustHexToAddress("0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	adapter.Underlying().SetBalance(sender, big.NewInt(10_000_000_000_000_000))

	header := &types.Header{
		Number:    1,
		Timestamp: 1700000100,
	}

	// Minimal EVM contract:
	// Constructor returns 7 bytes of runtime code:
	// Runtime code: 60 00 35 60 00 55 00 (CALLDATALOAD(0) -> SSTORE(0) -> STOP)
	// Deployment code: 60 07 60 0c 60 00 39 60 07 60 00 f3 60 00 35 60 00 55 00
	deployBytecode, _ := hex.DecodeString("6007600c60003960076000f360003560005500")

	deployTx := types.NewContractCreation(
		0,
		big.NewInt(0),
		100_000,
		big.NewInt(1),
		deployBytecode,
	)

	result, err := vm.ApplyTransaction(sender, deployTx, header, adapter)
	if err != nil {
		t.Fatalf("apply deploy transaction failed: %v", err)
	}
	if result.Status != 1 {
		t.Fatalf("contract deployment failed: %v", result.Err)
	}
	if result.ContractAddress == nil {
		t.Fatalf("contract address is nil")
	}

	contractAddr := *result.ContractAddress

	// Verify runtime code was stored
	code := adapter.GetCode(vm.ToCommonAddress(contractAddr))
	if len(code) != 7 {
		t.Fatalf("expected 7 bytes of runtime code, got %d", len(code))
	}

	// 2. Call contract to write 0x00...0042 into storage slot 0
	calldata := make([]byte, 32)
	calldata[31] = 0x42

	callTx := types.NewTransaction(
		1,
		contractAddr,
		big.NewInt(0),
		100_000,
		big.NewInt(1),
		calldata,
	)

	callResult, err := vm.ApplyTransaction(sender, callTx, header, adapter)
	if err != nil {
		t.Fatalf("apply call transaction failed: %v", err)
	}
	if callResult.Status != 1 {
		t.Fatalf("contract call failed: %v", callResult.Err)
	}

	// Verify slot 0 in contract storage
	slot0 := types.ZeroHash
	storedVal := adapter.Underlying().GetState(contractAddr, slot0)
	var expectedStored types.Hash
	expectedStored[31] = 0x42

	if storedVal != expectedStored {
		t.Fatalf("expected storage slot 0 to be %s, got %s", expectedStored.Hex(), storedVal.Hex())
	}
}

func TestEVMRevertRollback(t *testing.T) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}
	adapter := vm.NewStateDBAdapter(stateDB)

	sender := types.MustHexToAddress("0xBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB")
	adapter.Underlying().SetBalance(sender, big.NewInt(10_000_000_000_000_000))

	header := &types.Header{
		Number:    1,
		Timestamp: 1700000100,
	}

	// Deploy a contract that writes to slot 0 and then unconditionally executes REVERT:
	// Runtime code:
	// 60 77 60 00 55 (SSTORE slot 0 = 0x77)
	// 60 00 60 00 fd (REVERT 0, 0)
	// Total 11 bytes runtime.
	// Deployment code: 60 0b 60 0c 60 00 39 60 0b 60 00 f3 60 77 60 00 55 60 00 60 00 fd
	deployBytecode, _ := hex.DecodeString("600b600c600039600b6000f3607760005560006000fd")

	deployTx := types.NewContractCreation(
		0,
		big.NewInt(0),
		100_000,
		big.NewInt(1),
		deployBytecode,
	)

	result, err := vm.ApplyTransaction(sender, deployTx, header, adapter)
	if err != nil || result.Status != 1 {
		t.Fatalf("deployment failed: %v", err)
	}
	contractAddr := *result.ContractAddress

	// Ensure slot 0 is zero before call
	slot0 := types.ZeroHash
	if !adapter.Underlying().GetState(contractAddr, slot0).IsZero() {
		t.Fatalf("expected slot 0 to be zero initially")
	}

	// Now call the reverting contract
	callTx := types.NewTransaction(
		1,
		contractAddr,
		big.NewInt(0),
		100_000,
		big.NewInt(1),
		nil,
	)

	callResult, err := vm.ApplyTransaction(sender, callTx, header, adapter)
	if err != nil {
		t.Fatalf("execution error: %v", err)
	}
	if callResult.Status != 0 {
		t.Fatalf("expected call to fail/revert, but got status %d", callResult.Status)
	}

	// Assert slot 0 was rolled back to zero and NOT corrupted!
	valAfterRevert := adapter.Underlying().GetState(contractAddr, slot0)
	if !valAfterRevert.IsZero() {
		t.Fatalf("state rollback failed! Expected slot 0 to be zero, got %s", valAfterRevert.Hex())
	}
}
