#!/usr/bin/env bash
# ==============================================================================
# ChainRWA 4-Node Validator Testnet Orchestration Script
# ==============================================================================
# Launches a 4-node BFT consensus cluster (n=4, f=1, Quorum Q=3) across
# localhost ports with automatic bootstrap peer discovery.
#
# Usage:
#   chmod +x scripts/start-testnet.sh
#   ./scripts/start-testnet.sh
#
# Requirements:
#   - Go 1.27+ installed
#   - chainRWA project directory
# ==============================================================================

set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="$DIR/chainrwa_bin"

echo "================================================================================"
echo "     Starting 4-Node ChainRWA BFT Consensus P2P Local Testnet (n=4, f=1)       "
echo "================================================================================"

# Step 1: Build node daemon binary
echo "[1/6] Compiling node binary..."
CGO_ENABLED=0 go build -o "$BIN" "$DIR/cmd/chainrwa"
echo "  [✓] Binary compiled: $BIN"

# Step 2: Prepare clean data directories
echo "[2/6] Cleaning and preparing local node data directories..."
rm -rf "$DIR/.chainrwa"
mkdir -p "$DIR/.chainrwa/node0" "$DIR/.chainrwa/node1" "$DIR/.chainrwa/node2" "$DIR/.chainrwa/node3"

# Step 3: Start Node 0 (Initial Seed Bootstrap Node)
echo "[3/6] Starting Node 0 (Bootstrap Seed Node, P2P: 9000, RPC: 8545)..."
"$BIN" \
  --p2p-port 9000 \
  --rpc-port 8545 \
  --node-index 0 \
  --data-dir "$DIR/.chainrwa/node0" > "$DIR/.chainrwa/node0.log" 2>&1 &
PID0=$!

# Wait for Node 0 to finish binding
sleep 3

# Step 4: Extract Node 0 multiaddress from log
BOOTSTRAP_ADDR=""
if [ -f "$DIR/.chainrwa/node0.log" ]; then
    BOOTSTRAP_ADDR=$(grep -m 1 "MULTIADDR" "$DIR/.chainrwa/node0.log" | awk '{print $2}' | grep "/ip4/127.0.0.1/tcp/9000/p2p/")
    if [ -z "$BOOTSTRAP_ADDR" ]; then
        # Fallback: get any MULTIADDR line
        BOOTSTRAP_ADDR=$(grep -m 1 "MULTIADDR" "$DIR/.chainrwa/node0.log" | awk '{print $2}')
    fi
fi

if [ -z "$BOOTSTRAP_ADDR" ]; then
    echo "  [!] Warning: Could not extract Node 0 bootstrap multiaddress from log."
    echo "      Nodes 1-3 will rely on mDNS/DHT for peer discovery."
else
    echo "  [✓] Node 0 Bootstrap Multiaddress: $BOOTSTRAP_ADDR"
fi

# Step 5: Start Nodes 1, 2, and 3 with bootstrap connection to Node 0
echo "[4/6] Starting Nodes 1, 2, 3 with bootstrap to Node 0..."

"$BIN" \
  --p2p-port 9001 \
  --rpc-port 8546 \
  --node-index 1 \
  --bootstrap "$BOOTSTRAP_ADDR" \
  --data-dir "$DIR/.chainrwa/node1" > "$DIR/.chainrwa/node1.log" 2>&1 &
PID1=$!

"$BIN" \
  --p2p-port 9002 \
  --rpc-port 8547 \
  --node-index 2 \
  --bootstrap "$BOOTSTRAP_ADDR" \
  --data-dir "$DIR/.chainrwa/node2" > "$DIR/.chainrwa/node2.log" 2>&1 &
PID2=$!

"$BIN" \
  --p2p-port 9003 \
  --rpc-port 8548 \
  --node-index 3 \
  --bootstrap "$BOOTSTRAP_ADDR" \
  --data-dir "$DIR/.chainrwa/node3" > "$DIR/.chainrwa/node3.log" 2>&1 &
PID3=$!

# Step 6: Confirmation
echo "[5/6] Waiting for peer mesh convergence..."
sleep 3

echo "[6/6] All 4 validator nodes started in background."
echo ""
echo "  ┌─────────────────────────────────────────────────────────────────────────┐"
echo "  │  Node  │ P2P Port │ RPC Port │ PID     │ RPC Endpoint                  │"
echo "  ├────────┼──────────┼──────────┼─────────┼───────────────────────────────│"
printf "  │  0     │ 9000     │ 8545     │ %-7s │ http://127.0.0.1:8545         │\n" "$PID0"
printf "  │  1     │ 9001     │ 8546     │ %-7s │ http://127.0.0.1:8546         │\n" "$PID1"
printf "  │  2     │ 9002     │ 8547     │ %-7s │ http://127.0.0.1:8547         │\n" "$PID2"
printf "  │  3     │ 9003     │ 8548     │ %-7s │ http://127.0.0.1:8548         │\n" "$PID3"
echo "  └─────────────────────────────────────────────────────────────────────────┘"
echo ""
echo "  Logs: $DIR/.chainrwa/node{0,1,2,3}.log"
echo ""
echo "  To verify tx gossip, send a transaction to Node 0:"
echo '    curl -X POST http://127.0.0.1:8545 -H "Content-Type: application/json" \'
echo '      -d '"'"'{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}'"'"''
echo ""
echo "  To terminate cluster:"
echo "    kill $PID0 $PID1 $PID2 $PID3"
echo "    # Or run: ./scripts/stop-testnet.sh"
echo ""

# Save PIDs for stop script
echo "$PID0 $PID1 $PID2 $PID3" > "$DIR/.chainrwa/testnet.pids"
