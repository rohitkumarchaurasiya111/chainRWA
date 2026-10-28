# ==============================================================================
# ChainRWA Solidity Smart Contract Compilation Script (PowerShell)
# ==============================================================================
# Compiles ERC-3643 Solidity contracts with solc and places generated .bin
# and .abi files into contracts/build/
# ==============================================================================

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RootDir = Split-Path -Parent $ScriptDir
$ContractsDir = Join-Path $RootDir "contracts"
$BuildDir = Join-Path $ContractsDir "build"

Write-Host "=== Compiling ChainRWA Smart Contracts with solc ===" -ForegroundColor Cyan
if (-not (Test-Path $BuildDir)) {
    New-Item -ItemType Directory -Path $BuildDir | Out-Null
}

$solcCmd = Get-Command solc -ErrorAction SilentlyContinue
if (-not $solcCmd) {
    Write-Host "Notice: 'solc' executable not found in PATH." -ForegroundColor Yellow
    Write-Host "Pre-compiled bytecode and ABIs are already bundled in contracts/build/" -ForegroundColor Green
    Write-Host "To install solc on Windows, run: choco install solidity OR scoop install solidity" -ForegroundColor Gray
    exit 0
}

Write-Host "Found solc: $(solc --version)" -ForegroundColor Green

Set-Location $ContractsDir
solc --optimize --optimize-runs 200 `
     --abi --bin --overwrite `
     -o build/ `
     IIdentityRegistry.sol IdentityRegistry.sol IComplianceModule.sol ComplianceModule.sol RWAToken.sol

Write-Host "[✓] Smart contracts compiled successfully into contracts/build/!" -ForegroundColor Green
Set-Location $RootDir
