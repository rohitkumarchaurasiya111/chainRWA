#!/usr/bin/env bash
# ==============================================================================
# ChainRWA Stop Testnet Script
# ==============================================================================

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PID_FILE="$DIR/.chainrwa/testnet.pids"

if [ -f "$PID_FILE" ]; then
    PIDS=$(cat "$PID_FILE")
    for pid in $PIDS; do
        kill "$pid" 2>/dev/null || true
    done
    rm -f "$PID_FILE"
    echo "[✓] All testnet nodes terminated (PIDs: $PIDS)."
else
    pkill -f "chainrwa" 2>/dev/null || true
    echo "[✓] All running chainrwa testnet processes terminated."
fi
