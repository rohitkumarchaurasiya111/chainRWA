#!/usr/bin/env bash
# ==============================================================================
# ChainRWA: Observability & Operator Portal Launcher
# ==============================================================================
# Connects to Node 0 (http://127.0.0.1:8545) and opens the live web dashboard.
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(dirname "$SCRIPT_DIR")"
cd "$ROOT_DIR"

CYAN='\033[0;36m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BOLD='\033[1m'
NC='\033[0m'

echo -e "${CYAN}================================================================================${NC}"
echo -e "${BOLD}${CYAN}      ChainRWA: Web Telemetry, Explorer & Compliance Portal Launcher            ${NC}"
echo -e "${CYAN}================================================================================${NC}"

# Check if Node 0 is active on port 8545
echo "• Probing ChainRWA Node 0 JSON-RPC at http://127.0.0.1:8545..."
if curl -s -X POST http://127.0.0.1:8545 -H "Content-Type: application/json" -d '{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}' | grep -q "result"; then
    echo -e "${GREEN}[✓] Node 0 is online and responsive.${NC}"
else
    echo -e "${YELLOW}[!] Node 0 is not currently running on port 8545.${NC}"
    echo "    Spawning background testnet cluster for you..."
    go run scripts/run_testnet.go > .chainrwa_cluster.log 2>&1 &
    sleep 3
fi

DASHBOARD_URL="http://127.0.0.1:8545/dashboard/"
echo -e "\n${BOLD}${GREEN}[✓] Launching ChainRWA Dashboard at:${NC} ${CYAN}${DASHBOARD_URL}${NC}"
echo "    • Consensus & Cluster Health Monitor (HotStuff BFT)"
echo "    • On-Chain Block & Transaction Explorer"
echo "    • RWA Compliance & Investor Identity Operations Console"

# Open in default browser based on OS
if command -v xdg-open > /dev/null; then
    xdg-open "$DASHBOARD_URL" &
elif command -v open > /dev/null; then
    open "$DASHBOARD_URL" &
elif command -v explorer.exe > /dev/null; then
    explorer.exe "$DASHBOARD_URL" &
else
    echo "Please open $DASHBOARD_URL in your web browser."
fi

echo -e "\n${CYAN}================================================================================${NC}"
