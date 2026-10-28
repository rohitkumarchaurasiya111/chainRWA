#!/usr/bin/env bash
# ==============================================================================
# ChainRWA: Academic Evaluation & Zero-Dependency Quickstart Harness
# ==============================================================================
# Spawns a 4-node Byzantine Fault Tolerant (BFT) Layer-1 cluster with embedded
# EVM and real-time observability dashboard using Docker and Docker Compose.
#
# Usage:
#   chmod +x scripts/evaluator_quickstart.sh
#   ./scripts/evaluator_quickstart.sh
#
# Teardown:
#   docker compose down -v
# ==============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(dirname "$SCRIPT_DIR")"
cd "$ROOT_DIR"

RED='\033[0;31m'
GREEN='\033[0;32m'
CYAN='\033[0;36m'
YELLOW='\033[1;33m'
BOLD='\033[1m'
NC='\033[0m'

echo -e "${CYAN}================================================================================${NC}"
echo -e "${BOLD}${CYAN}      ChainRWA: Zero-Dependency Containerized Evaluation Harness                ${NC}"
echo -e "${CYAN}================================================================================${NC}"

# ------------------------------------------------------------------------------
# 1. Environment & Prerequisite Verification
# ------------------------------------------------------------------------------
echo -e "\n${BOLD}${YELLOW}[1/5] Verifying Containerization Prerequisites...${NC}"

if ! command -v docker >/dev/null 2>&1; then
    echo -e "${RED}Error: Docker is not installed or not in PATH.${NC}"
    echo "Please install Docker Desktop / Docker Engine: https://docs.docker.com/get-docker/"
    exit 1
fi

if ! docker info >/dev/null 2>&1; then
    echo -e "${RED}Error: Docker daemon is not running.${NC}"
    echo "Please launch Docker Desktop or start the dockerd service and retry."
    exit 1
fi

# Detect docker compose plugin vs standalone docker-compose
if docker compose version >/dev/null 2>&1; then
    COMPOSE_CMD="docker compose"
elif command -v docker-compose >/dev/null 2>&1; then
    COMPOSE_CMD="docker-compose"
else
    echo -e "${RED}Error: Neither 'docker compose' nor 'docker-compose' was found.${NC}"
    exit 1
fi

echo -e "${GREEN}[✓] Docker Engine and Compose verified (${COMPOSE_CMD}).${NC}"

# ------------------------------------------------------------------------------
# 2. Build & Launch 4-Node Testnet Cluster
# ------------------------------------------------------------------------------
echo -e "\n${BOLD}${YELLOW}[2/5] Building & Launching 4-Node BFT Testnet Cluster...${NC}"
echo "  • Building multi-stage static binaries and spinning up containers..."
$COMPOSE_CMD up -d --build

echo "  • Waiting for container health checks to converge..."
$COMPOSE_CMD ps

# ------------------------------------------------------------------------------
# 3. Consensus Convergence & Finality Polling
# ------------------------------------------------------------------------------
echo -e "\n${BOLD}${YELLOW}[3/5] Polling BFT Consensus Engine for Block Finalization...${NC}"
RPC_URL="http://127.0.0.1:8545"

MAX_ATTEMPTS=30
CURRENT_HEIGHT=0

echo -n "  • Awaiting initial block proposal and finality"
for ((i=1; i<=MAX_ATTEMPTS; i++)); do
    echo -n "."
    RESP=$(curl -s -X POST -H "Content-Type: application/json" \
        -d '{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}' "$RPC_URL" 2>/dev/null || echo "")

    if echo "$RESP" | grep -q "result"; then
        HEX_VAL=$(echo "$RESP" | sed -E 's/.*"result":"([^"]+)".*/\1/')
        if [ "$HEX_VAL" != "0x0" ] && [ -n "$HEX_VAL" ]; then
            CURRENT_HEIGHT=$((HEX_VAL))
            break
        fi
    fi
    sleep 1
done
echo ""

if [ "$CURRENT_HEIGHT" -ge 1 ]; then
    echo -e "${GREEN}[✓] Consensus converged! Cluster is actively finalizing blocks (Height: ${CURRENT_HEIGHT}).${NC}"
else
    echo -e "${YELLOW}[!] Node reachable, waiting for additional rounds... (Proceeding with verification)${NC}"
fi

# ------------------------------------------------------------------------------
# 4. Zero-Dependency Contract Deployment & RWA Lifecycle Verification
# ------------------------------------------------------------------------------
echo -e "\n${BOLD}${YELLOW}[4/5] Executing ERC-3643 Deployment & Institutional Lifecycle Demo...${NC}"

if command -v go >/dev/null 2>&1; then
    echo "  • Running automated deployment via local Go runtime..."
    go run scripts/deploy_rwa.go -rpc http://127.0.0.1:8545
    echo "  • Running full compliance lifecycle verification suite..."
    go run scripts/test_rwa_lifecycle.go -rpc http://127.0.0.1:8545
else
    echo "  • Host has no Go toolchain. Running zero-dependency deployment container..."
    docker run --rm \
        --network chainrwa-net \
        -v "$ROOT_DIR:/app" \
        -w /app \
        golang:1.24-alpine \
        sh -c "go run scripts/deploy_rwa.go -rpc http://validator-1:8545 && go run scripts/test_rwa_lifecycle.go -rpc http://validator-1:8545"
fi

echo -e "${GREEN}[✓] Smart contract deployment and compliance verification completed successfully.${NC}"

# Query node status using the container's built-in rwa-cli tool
echo -e "\n  • Current Node & Cluster Status (via rwa-cli inside container):"
docker exec chainrwa-validator-1 rwa-cli status --node http://localhost:8545 || true

# ------------------------------------------------------------------------------
# 5. Summary & Evaluation Access Instructions
# ------------------------------------------------------------------------------
echo -e "\n${CYAN}================================================================================${NC}"
echo -e "${BOLD}${GREEN}               ChainRWA Testnet Cluster is LIVE & OPERATIONAL                   ${NC}"
echo -e "${CYAN}================================================================================${NC}"
echo -e "${BOLD}Access Endpoints:${NC}"
echo -e "  • ${BOLD}Web Observability & Compliance Portal:${NC} ${CYAN}http://localhost:3000${NC}"
echo -e "  • ${BOLD}Validator-1 Native Console:${NC}            ${CYAN}http://localhost:8545/dashboard/${NC}"
echo -e "  • ${BOLD}Validator-1 JSON-RPC & Telemetry:${NC}       ${CYAN}http://localhost:8545${NC}"
echo -e "  • ${BOLD}Validator-2 JSON-RPC:${NC}                   ${CYAN}http://localhost:8546${NC}"
echo -e "  • ${BOLD}Validator-3 JSON-RPC:${NC}                   ${CYAN}http://localhost:8547${NC}"
echo -e "  • ${BOLD}Validator-4 JSON-RPC:${NC}                   ${CYAN}http://localhost:8548${NC}"
echo -e "  • ${BOLD}Prometheus Metrics:${NC}                     ${CYAN}http://localhost:8545/metrics${NC}"
echo -e "  • ${BOLD}Multi-Node Cluster API:${NC}                 ${CYAN}http://localhost:8545/api/cluster${NC}"

echo -e "\n${BOLD}Useful Evaluation Commands:${NC}"
echo -e "  • Tail multi-node logs:           ${YELLOW}$COMPOSE_CMD logs -f${NC}"
echo -e "  • Tail specific validator:        ${YELLOW}$COMPOSE_CMD logs -f validator-1${NC}"
echo -e "  • Inspect block header:           ${YELLOW}docker exec chainrwa-validator-1 rwa-cli inspect-block 1${NC}"
echo -e "  • Query RWA token compliance:     ${YELLOW}docker exec chainrwa-validator-1 rwa-cli rwa-status${NC}"
echo -e "  • Clean teardown & reset state:   ${YELLOW}$COMPOSE_CMD down -v${NC}"
echo -e "${CYAN}================================================================================${NC}\n"
