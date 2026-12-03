# ==============================================================================
# ChainRWA: Observability & Operator Portal Launcher (PowerShell)
# ==============================================================================
# Connects to Node 0 (http://127.0.0.1:8545) and opens the live web dashboard.
# ==============================================================================

$ErrorActionPreference = "Stop"
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$rootDir = Split-Path -Parent $scriptDir
Set-Location $rootDir

Write-Host "================================================================================" -ForegroundColor Cyan
Write-Host "      ChainRWA: Web Telemetry, Explorer & Compliance Portal Launcher            " -ForegroundColor Cyan
Write-Host "================================================================================" -ForegroundColor Cyan

# Check if Node 0 is active on port 8545
Write-Host "* Probing ChainRWA Node 0 JSON-RPC at http://127.0.0.1:8545..."
$isOnline = $false
try {
    $resp = Invoke-RestMethod -Uri "http://127.0.0.1:8545" -Method Post -ContentType "application/json" -Body '{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}' -TimeoutSec 2 -ErrorAction SilentlyContinue
    if ($resp.result -ne $null) {
        $isOnline = $true
    }
} catch { }

if ($isOnline) {
    Write-Host "[OK] Node 0 is online and responsive." -ForegroundColor Green
} else {
    Write-Host "[!] Node 0 is not currently running on port 8545." -ForegroundColor Yellow
    Write-Host "    Spawning background testnet cluster for you..." -ForegroundColor Cyan
    Start-Process -FilePath "go" -ArgumentList "run scripts/run_testnet.go" -NoNewWindow -RedirectStandardOutput ".chainrwa_cluster.log" -RedirectStandardError ".chainrwa_cluster.err.log"
    Start-Sleep -Seconds 3
}

$dashboardUrl = "http://127.0.0.1:8545/dashboard/"
Write-Host "`n[OK] Launching ChainRWA Dashboard at: $dashboardUrl" -ForegroundColor Green
Write-Host "    * Consensus & Cluster Health Monitor (HotStuff BFT)"
Write-Host "    * On-Chain Block & Transaction Explorer"
Write-Host "    * RWA Compliance & Investor Identity Operations Console"

Start-Process $dashboardUrl

Write-Host "`n================================================================================" -ForegroundColor Cyan
