#!/usr/bin/env bash
# ==============================================================================
# ChainRWA Solidity Smart Contract Compilation Script
# ==============================================================================
# Compiles ERC-3643 Solidity contracts with solc (with Shanghai / Cancun EVM)
# and places generated .bin and .abi files into contracts/build/
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(dirname "$SCRIPT_DIR")"
CONTRACTS_DIR="$ROOT_DIR/contracts"
BUILD_DIR="$CONTRACTS_DIR/build"

echo "=== Compiling ChainRWA Smart Contracts with solc ==="
mkdir -p "$BUILD_DIR"

if ! command -v solc &> /dev/null; then
    echo "Warning: 'solc' not found in PATH."
    echo "You can install solc via:"
    echo "  - macOS: brew install solidity"
    echo "  - Linux: sudo add-apt-repository ppa:ethereum/ethereum && sudo apt-get install solc"
    echo "  - Windows: choco install solidity / scoop install solidity"
    echo "  - Node: npm install -g solc"
    echo ""
    echo "Note: Pre-compiled bytecode and ABIs are already bundled in contracts/build/"
    exit 0
fi

echo "Found solc version: $(solc --version | head -n 2 | tail -n 1)"

cd "$CONTRACTS_DIR"
solc --optimize --optimize-runs 200 \
     --abi --bin --overwrite \
     -o build/ \
     IIdentityRegistry.sol IdentityRegistry.sol IComplianceModule.sol ComplianceModule.sol RWAToken.sol

echo "[✓] Smart contracts compiled successfully into contracts/build/!"
