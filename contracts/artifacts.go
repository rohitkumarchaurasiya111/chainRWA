package contracts

import (
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

//go:embed build/IdentityRegistry_sol_IdentityRegistry.bin
var IdentityRegistryBinHex string

//go:embed build/IdentityRegistry_sol_IdentityRegistry.abi
var IdentityRegistryABIJSON string

//go:embed build/ComplianceModule_sol_ComplianceModule.bin
var ComplianceModuleBinHex string

//go:embed build/ComplianceModule_sol_ComplianceModule.abi
var ComplianceModuleABIJSON string

//go:embed build/RWAToken_sol_RWAToken.bin
var RWATokenBinHex string

//go:embed build/RWAToken_sol_RWAToken.abi
var RWATokenABIJSON string

//go:embed build/RWAMarketplace_sol_RWAMarketplace.bin
var RWAMarketplaceBinHex string

//go:embed build/RWAMarketplace_sol_RWAMarketplace.abi
var RWAMarketplaceABIJSON string

// Parsed ABIs
var (
	IdentityRegistryABI abi.ABI
	ComplianceModuleABI abi.ABI
	RWATokenABI         abi.ABI
	RWAMarketplaceABI   abi.ABI
)

func init() {
	var err error
	IdentityRegistryABI, err = abi.JSON(strings.NewReader(IdentityRegistryABIJSON))
	if err != nil {
		panic(fmt.Sprintf("failed to parse IdentityRegistry ABI: %v", err))
	}

	ComplianceModuleABI, err = abi.JSON(strings.NewReader(ComplianceModuleABIJSON))
	if err != nil {
		panic(fmt.Sprintf("failed to parse ComplianceModule ABI: %v", err))
	}

	RWATokenABI, err = abi.JSON(strings.NewReader(RWATokenABIJSON))
	if err != nil {
		panic(fmt.Sprintf("failed to parse RWAToken ABI: %v", err))
	}

	RWAMarketplaceABI, err = abi.JSON(strings.NewReader(RWAMarketplaceABIJSON))
	if err != nil {
		panic(fmt.Sprintf("failed to parse RWAMarketplace ABI: %v", err))
	}
}

// GetBytecode decodes a hex-encoded bytecode string into raw bytes.
func GetBytecode(hexStr string) ([]byte, error) {
	trimmed := strings.TrimSpace(hexStr)
	trimmed = strings.TrimPrefix(trimmed, "0x")
	return hex.DecodeString(trimmed)
}

// EncodeConstructorAppends appends ABI-encoded constructor arguments to deployment bytecode.
func EncodeConstructor(bytecodeHex string, contractABI abi.ABI, args ...interface{}) ([]byte, error) {
	code, err := GetBytecode(bytecodeHex)
	if err != nil {
		return nil, fmt.Errorf("failed to decode bytecode: %w", err)
	}

	if len(args) == 0 {
		return code, nil
	}

	packedArgs, err := contractABI.Constructor.Inputs.Pack(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to pack constructor args: %w", err)
	}

	return append(code, packedArgs...), nil
}
