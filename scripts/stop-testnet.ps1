# ==============================================================================
# ChainRWA Stop Testnet Script (PowerShell)
# ==============================================================================

Get-Process -Name "chainrwa" -ErrorAction SilentlyContinue | Stop-Process -Force
Write-Host "[✓] All running chainrwa testnet processes terminated." -ForegroundColor Green
