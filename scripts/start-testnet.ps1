# ==============================================================================
# ChainRWA 4-Node Validator Testnet Orchestration Script (PowerShell)
# ==============================================================================
# Launches a 4-node BFT consensus cluster (n=4, f=1, Quorum Q=3) across
# localhost ports with automatic bootstrap peer discovery.
#
# Usage:
#   .\scripts\start-testnet.ps1
# ==============================================================================

$ErrorActionPreference = "Stop"

$Dir = Split-Path -Parent $PSScriptRoot
$Bin = Join-Path $Dir "chainrwa.exe"

Write-Host "================================================================================" -ForegroundColor Cyan
Write-Host "     Starting 4-Node ChainRWA BFT Consensus P2P Local Testnet (n=4, f=1)       " -ForegroundColor Cyan
Write-Host "================================================================================" -ForegroundColor Cyan

# 1. Compile binary
Write-Host "[1/6] Compiling node binary..." -ForegroundColor Yellow
$env:CGO_ENABLED = "0"
go build -o $Bin "$Dir\cmd\chainrwa"
Write-Host "  [OK] Binary compiled: $Bin" -ForegroundColor Green

# 2. Clean directories
Write-Host "[2/6] Cleaning and preparing local node data directories..." -ForegroundColor Yellow
$DataDir = Join-Path $Dir ".chainrwa"
if (Test-Path $DataDir) {
    Remove-Item -Recurse -Force $DataDir
}
New-Item -ItemType Directory -Path "$DataDir\node0" -Force | Out-Null
New-Item -ItemType Directory -Path "$DataDir\node1" -Force | Out-Null
New-Item -ItemType Directory -Path "$DataDir\node2" -Force | Out-Null
New-Item -ItemType Directory -Path "$DataDir\node3" -Force | Out-Null

# 3. Start Node 0 (Bootstrap Seed)
Write-Host "[3/6] Starting Node 0 (Bootstrap Seed Node, P2P: 9000, RPC: 8545)..." -ForegroundColor Yellow
$p0 = Start-Process -FilePath $Bin `
    -ArgumentList "--p2p-port 9000 --rpc-port 8545 --node-index 0 --data-dir `"$DataDir\node0`"" `
    -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput "$DataDir\node0.log" `
    -RedirectStandardError "$DataDir\node0_err.log"

Start-Sleep -Seconds 3

# 4. Extract Node 0 multiaddress
$bootstrapAddr = ""
if (Test-Path "$DataDir\node0.log") {
    $lines = Get-Content "$DataDir\node0.log"
    foreach ($line in $lines) {
        if ($line -match "MULTIADDR\s+(/ip4/127\.0\.0\.1/tcp/9000/p2p/\S+)") {
            $bootstrapAddr = $Matches[1]
            break
        }
    }
    if (-not $bootstrapAddr) {
        $matchLine = $lines | Select-String -Pattern "MULTIADDR\s+(\S+)" | Select-Object -First 1
        if ($matchLine) {
            $bootstrapAddr = ($matchLine.Matches[0].Groups[1].Value)
        }
    }
}

if ($bootstrapAddr) {
    Write-Host "  [OK] Node 0 Bootstrap Multiaddress: $bootstrapAddr" -ForegroundColor Green
} else {
    Write-Host "  [!] Warning: Could not extract Node 0 bootstrap multiaddress." -ForegroundColor Yellow
    Write-Host "      Nodes 1-3 will rely on mDNS/DHT for discovery." -ForegroundColor Yellow
}

# 5. Start Nodes 1, 2, 3
Write-Host "[4/6] Starting Nodes 1, 2, 3 with bootstrap to Node 0..." -ForegroundColor Yellow

$p1 = Start-Process -FilePath $Bin `
    -ArgumentList "--p2p-port 9001 --rpc-port 8546 --node-index 1 --bootstrap `"$bootstrapAddr`" --data-dir `"$DataDir\node1`"" `
    -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput "$DataDir\node1.log" `
    -RedirectStandardError "$DataDir\node1_err.log"

$p2 = Start-Process -FilePath $Bin `
    -ArgumentList "--p2p-port 9002 --rpc-port 8547 --node-index 2 --bootstrap `"$bootstrapAddr`" --data-dir `"$DataDir\node2`"" `
    -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput "$DataDir\node2.log" `
    -RedirectStandardError "$DataDir\node2_err.log"

$p3 = Start-Process -FilePath $Bin `
    -ArgumentList "--p2p-port 9003 --rpc-port 8548 --node-index 3 --bootstrap `"$bootstrapAddr`" --data-dir `"$DataDir\node3`"" `
    -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput "$DataDir\node3.log" `
    -RedirectStandardError "$DataDir\node3_err.log"

# 6. Confirmation
Write-Host "[5/6] Waiting for peer mesh convergence..." -ForegroundColor Yellow
Start-Sleep -Seconds 3

Write-Host "[6/6] All 4 validator nodes running in background." -ForegroundColor Green
Write-Host ""
Write-Host "  Node 0: PID=$($p0.Id) | P2P=9000 | RPC=http://127.0.0.1:8545" -ForegroundColor White
Write-Host "  Node 1: PID=$($p1.Id) | P2P=9001 | RPC=http://127.0.0.1:8546" -ForegroundColor White
Write-Host "  Node 2: PID=$($p2.Id) | P2P=9002 | RPC=http://127.0.0.1:8547" -ForegroundColor White
Write-Host "  Node 3: PID=$($p3.Id) | P2P=9003 | RPC=http://127.0.0.1:8548" -ForegroundColor White
Write-Host ""
Write-Host "  Logs: $DataDir\node{0..3}.log" -ForegroundColor DarkGray
Write-Host ""
Write-Host "  To verify, query block number on Node 0:" -ForegroundColor Yellow
Write-Host '    curl -X POST http://127.0.0.1:8545 -H "Content-Type: application/json" -d "{\"jsonrpc\":\"2.0\",\"method\":\"eth_blockNumber\",\"params\":[],\"id\":1}"' -ForegroundColor White
Write-Host ""
Write-Host "  To stop cluster:" -ForegroundColor Yellow
Write-Host "    Stop-Process -Id $($p0.Id), $($p1.Id), $($p2.Id), $($p3.Id)" -ForegroundColor White
Write-Host "    # Or run: .\scripts\stop-testnet.ps1" -ForegroundColor DarkGray
