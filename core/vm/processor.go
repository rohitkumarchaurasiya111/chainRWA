package vm

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"

	"chainRWA/core/types"
)

// DefaultChainConfig provides a production EVM configuration with modern opcodes enabled.
var DefaultChainConfig = &params.ChainConfig{
	ChainID:             big.NewInt(1337),
	HomesteadBlock:      big.NewInt(0),
	EIP150Block:         big.NewInt(0),
	EIP155Block:         big.NewInt(0),
	EIP158Block:         big.NewInt(0),
	ByzantiumBlock:      big.NewInt(0),
	ConstantinopleBlock: big.NewInt(0),
	PetersburgBlock:     big.NewInt(0),
	IstanbulBlock:       big.NewInt(0),
	MuirGlacierBlock:    big.NewInt(0),
	BerlinBlock:         big.NewInt(0),
	LondonBlock:         big.NewInt(0),
	MergeNetsplitBlock:  big.NewInt(0),
	ShanghaiTime:        new(uint64), // Shanghai enabled at t=0 (enables PUSH0, etc.)
	CancunTime:          new(uint64), // Cancun enabled at t=0 (enables MCOPY, TSTORE, TLOAD, etc.)
}

// ExecutionResult captures the output, gas accounting, and status of an EVM transaction.
type ExecutionResult struct {
	GasUsed         uint64
	ReturnData      []byte
	ContractAddress *types.Address
	Status          uint64 // 1: Success, 0: Revert / Error
	Logs            []*gethtypes.Log
	Err             error
}

// CalculateIntrinsicGas estimates baseline gas for transaction validation.
func CalculateIntrinsicGas(data []byte, isContractCreation bool) uint64 {
	var gas uint64 = params.TxGas // 21,000 base
	if isContractCreation {
		gas += params.TxGasContractCreation // 32,000
	}
	for _, b := range data {
		if b == 0 {
			gas += params.TxDataZeroGas // 4
		} else {
			gas += params.TxDataNonZeroGasEIP2028 // 16
		}
	}
	return gas
}

// ApplyTransaction executes a state transition via the embedded EVM runtime.
func ApplyTransaction(sender types.Address, tx *types.Transaction, header *types.Header, stateDB *StateDBAdapter) (*ExecutionResult, error) {
	if tx == nil {
		return nil, errors.New("cannot apply nil transaction")
	}
	if header == nil {
		return nil, errors.New("cannot apply transaction with nil block header")
	}

	senderCommon := ToCommonAddress(sender)

	// Verify nonce
	currentNonce := stateDB.GetNonce(senderCommon)
	if tx.Nonce < currentNonce {
		return nil, fmt.Errorf("nonce too low: tx has %d, state has %d", tx.Nonce, currentNonce)
	}
	// Increment sender nonce for calls (evm.Create increments caller nonce internally)
	if !tx.IsContractCreation() {
		stateDB.SetNonce(senderCommon, currentNonce+1)
	}

	// Intrinsic gas calculation
	intrinsicGas := CalculateIntrinsicGas(tx.Data, tx.IsContractCreation())
	if tx.GasLimit < intrinsicGas {
		return nil, fmt.Errorf("intrinsic gas too low: provided %d, needed %d", tx.GasLimit, intrinsicGas)
	}
	execGas := tx.GasLimit - intrinsicGas

	// Set up BlockContext
	blockCtx := vm.BlockContext{
		CanTransfer: func(db vm.StateDB, addr common.Address, amount *uint256.Int) bool {
			return db.GetBalance(addr).Cmp(amount) >= 0
		},
		Transfer: func(db vm.StateDB, from, to common.Address, amount *uint256.Int) {
			db.SubBalance(from, amount)
			db.AddBalance(to, amount)
		},
		GetHash: func(n uint64) common.Hash {
			return ToCommonHash(header.ParentHash)
		},
		Coinbase:    common.Address{},
		BlockNumber: new(big.Int).SetUint64(header.Number),
		Time:        header.Timestamp,
		GasLimit:    30_000_000,
		BaseFee:     big.NewInt(0),
		Random:      &common.Hash{},
	}

	// Set up TxContext
	gp := big.NewInt(0)
	if tx.GasPrice != nil {
		gp.Set(tx.GasPrice)
	}
	txCtx := vm.TxContext{
		Origin:   senderCommon,
		GasPrice: gp,
	}

	// Prepare EIP-2929 Access lists
	var destCommon *common.Address
	if tx.To != nil {
		d := ToCommonAddress(*tx.To)
		destCommon = &d
	}
	rules := DefaultChainConfig.Rules(blockCtx.BlockNumber, true, blockCtx.Time)
	stateDB.Prepare(rules, senderCommon, blockCtx.Coinbase, destCommon, vm.ActivePrecompiles(rules), nil)

	// Instantiate EVM
	evm := vm.NewEVM(blockCtx, txCtx, stateDB, DefaultChainConfig, vm.Config{})

	// Take checkpoint snapshot before execution
	snapshot := stateDB.Snapshot()

	valU256 := uint256.NewInt(0)
	if tx.Value != nil && tx.Value.Sign() > 0 {
		var overflow bool
		valU256, overflow = uint256.FromBig(tx.Value)
		if overflow {
			return nil, errors.New("transaction value overflows uint256")
		}
	}

	var (
		ret         []byte
		leftOverGas uint64
		createdAddr common.Address
		evmErr      error
	)

	if tx.IsContractCreation() {
		// Contract Deployment
		ret, createdAddr, leftOverGas, evmErr = evm.Create(
			vm.AccountRef(senderCommon),
			tx.Data,
			execGas,
			valU256,
		)
	} else {
		// Contract Call or Plain Balance Transfer
		ret, leftOverGas, evmErr = evm.Call(
			vm.AccountRef(senderCommon),
			*destCommon,
			tx.Data,
			execGas,
			valU256,
		)
	}

	gasUsed := tx.GasLimit - leftOverGas

	if evmErr != nil {
		// Execution reverted or failed: roll back all state changes
		stateDB.RevertToSnapshot(snapshot)
		stateDB.SetNonce(senderCommon, currentNonce+1)
		return &ExecutionResult{
			GasUsed:    gasUsed,
			ReturnData: ret,
			Status:     0, // Reverted / Failed
			Logs:       nil,
			Err:        evmErr,
		}, nil
	}

	var resultAddr *types.Address
	if tx.IsContractCreation() {
		a := FromCommonAddress(createdAddr)
		resultAddr = &a
	}

	return &ExecutionResult{
		GasUsed:         gasUsed,
		ReturnData:      ret,
		ContractAddress: resultAddr,
		Status:          1, // Success
		Logs:            stateDB.Logs(),
		Err:             nil,
	}, nil
}
