# ChainRWA — Complete Usage Guide

> **ChainRWA** is a sovereign Layer-1 blockchain built in Go, engineered for compliant institutional
> Real-World Asset (RWA) tokenization. It features HotStuff BFT consensus, an embedded EVM, libp2p
> networking, and native ERC-3643 (T-REX) smart contracts.

---

## Table of Contents

1. [Prerequisites](#1-prerequisites)
2. [Project Structure at a Glance](#2-project-structure-at-a-glance)
3. [Method A — Docker Compose (Easiest)](#3-method-a--docker-compose-easiest)
4. [Method B — One-Click Demo Script (Windows)](#4-method-b--one-click-demo-script-windows)
5. [Method C — Manual Build with Go](#5-method-c--manual-build-with-go)
6. [Method D — Individual Scripts (Fine-Grained Control)](#6-method-d--individual-scripts-fine-grained-control)
7. [Using the rwa-cli Operator Tool](#7-using-the-rwa-cli-operator-tool)
8. [JSON-RPC API Reference](#8-json-rpc-api-reference)
9. [Deploying Smart Contracts (ERC-3643)](#9-deploying-smart-contracts-erc-3643)
10. [Running the Compliance Lifecycle Test](#10-running-the-compliance-lifecycle-test)
11. [Running Tests and Benchmarks](#11-running-tests-and-benchmarks)
12. [Web Observability Dashboard](#12-web-observability-dashboard)
13. [Stopping the Network](#13-stopping-the-network)
14. [Troubleshooting](#14-troubleshooting)

---

## 1. Prerequisites

Before running the project, make sure the following tools are installed:

| Tool | Minimum Version | How to Check | Download |
|------|----------------|-------------|----------|
| **Go** | 1.24+ | `go version` | https://go.dev/dl/ |
| **Docker Desktop** | Latest | `docker --version` | https://docs.docker.com/get-docker/ |
| **Docker Compose** | v2+ | `docker compose version` | Included with Docker Desktop |
| **Git** | Any | `git --version` | https://git-scm.com/ |
| **curl** | Any | `curl --version` | Pre-installed on Windows 10+ |

> **Note:** Go is only required for Methods B, C, and D. Docker alone is sufficient for Method A.

---

## 2. Project Structure at a Glance

```
chainRWA/
├── cmd/
│   ├── chainrwa/           <- Validator daemon entry point
│   └── rwa-cli/            <- Operator CLI tool
├── core/
│   ├── consensus/          <- HotStuff BFT state machine
│   ├── mempool/            <- Zero-MEV transaction pool
│   ├── state/              <- Merkle Patricia Trie
│   ├── storage/            <- Key-value persistence
│   ├── types/              <- Block, Tx, Receipt primitives
│   └── vm/                 <- Embedded EVM + StateDB
├── contracts/
│   ├── RWAToken.sol        <- ERC-3643 permissioned token
│   ├── IIdentityRegistry.sol <- On-chain KYC/AML registry
│   ├── IComplianceModule.sol <- Regulatory transfer gating
│   └── artifacts.go        <- Compiled ABI + bytecode
├── node/                   <- Node coordinator (consensus + RPC + VM)
├── p2p/                    <- libp2p GossipSub networking
├── rpc/                    <- Ethereum-compatible JSON-RPC server
├── scripts/                <- Automation and demo scripts
├── web/                    <- Web dashboard (HTML/CSS/JS)
├── bench/                  <- Benchmarks
├── test/                   <- Security and resilience test suites
├── chainrwa.exe            <- Pre-built daemon binary
├── rwa-cli.exe             <- Pre-built CLI binary
└── docker-compose.yml      <- 4-node cluster + dashboard
```

---

## 3. Method A — Docker Compose (Easiest)

**Best for:** Evaluators, quick demos, or anyone without Go installed.

Spins up a fully-networked **4-validator BFT cluster** plus the **Web Dashboard** automatically.

### Step 1 — Navigate to the project root

```powershell
cd c:\Coding\Projects\Blockchain\chainRWA
```

### Step 2 — Build and start all services

```powershell
docker compose up -d --build
```

This builds multi-stage Docker images and starts:

| Container | Role | Ports |
|-----------|------|-------|
| `chainrwa-validator-1` | Bootstrap seed node | `8545` (RPC), `9001` (P2P) |
| `chainrwa-validator-2` | Validator | `8546` (RPC), `9002` (P2P) |
| `chainrwa-validator-3` | Validator | `8547` (RPC), `9003` (P2P) |
| `chainrwa-validator-4` | Validator | `8548` (RPC), `9004` (P2P) |
| `chainrwa-dashboard` | Web portal | `http://localhost:3000` |

> Validators 2-4 wait for Validator 1 to pass its healthcheck before joining.

### Step 3 — Verify the cluster is running

```powershell
docker compose ps
```

All services should show `healthy` or `running`.

### Step 4 — Test the JSON-RPC endpoint

```powershell
curl -X POST http://localhost:8545 `
  -H "Content-Type: application/json" `
  -d '{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}'
```

You should receive a response like `{"jsonrpc":"2.0","id":1,"result":"0x5"}`.

### Step 5 — Open the Web Dashboard

Visit: **http://localhost:3000**

### Step 6 — View live logs

```powershell
# All nodes
docker compose logs -f

# Specific validator
docker compose logs -f validator-1
```

### Cleanup

```powershell
# Stop containers and remove all persistent volume data
docker compose down -v
```

---

## 4. Method B — One-Click Demo Script (Windows)

**Best for:** Full automated demonstration — builds, launches, tests, and verifies everything.

Requires **Go 1.24+** installed. No separate setup needed.

### Step 1 — Navigate to the project root

```powershell
cd c:\Coding\Projects\Blockchain\chainRWA
```

### Step 2 — Run the demo harness

```powershell
.\scripts\demo_defense.ps1
```

### What this script does automatically:

| Phase | Action |
|-------|--------|
| **A** | Compiles `chainrwa.exe` and `rwa-cli.exe` from source |
| **B** | Spawns a 4-node in-process BFT testnet on ports `8545-8548` |
| **C1** | Verifies 100% genesis state root parity across all 4 nodes |
| **C2** | Deploys the ERC-3643 contract suite (IdentityRegistry, ComplianceModule, RWAToken) |
| **C3** | Runs end-to-end compliance scenarios (KYC gating, freeze, lost-key recovery) |
| **C4** | Uses `rwa-cli` to inspect finalized token and latest block |
| **C5** | Injects a Byzantine fault (simulates one validator crash) and proves liveness |
| **D** | Prints final health audit summary |

> **Cleanup is automatic** — all background processes are terminated when the script exits.

---

## 5. Method C — Manual Build with Go

**Best for:** Developers who want full control over the build and execution process.

### Step 1 — Navigate to the project root

```powershell
cd c:\Coding\Projects\Blockchain\chainRWA
```

### Step 2 — Download all Go module dependencies

```powershell
go mod download
```

### Step 3 — Run the full unit test suite

```powershell
go test ./...
```

All tests should pass. Expected output ends with lines like:

```
ok  chainRWA/core/consensus   0.45s
ok  chainRWA/core/state       0.23s
ok  chainRWA/contracts        1.12s
```

### Step 4 — Compile the binaries

```powershell
# Build the validator daemon
go build -o chainrwa.exe cmd/chainrwa/main.go

# Build the operator CLI
go build -o rwa-cli.exe cmd/rwa-cli/main.go
```

### Step 5 — Start the 4-node testnet

```powershell
.\scripts\start-testnet.ps1
```

This will:
1. Compile the binary (if not already built)
2. Clean and prepare 4 data directories under `.chainrwa\`
3. Start **Node 0** (bootstrap seed) on `P2P: 9000`, `RPC: 8545`
4. Extract Node 0's libp2p multiaddress from its log
5. Start **Nodes 1, 2, 3** pointing at Node 0 for peer discovery
6. Print all PIDs and RPC endpoints

### Step 6 — Verify the nodes are running

```powershell
# Check block number on Node 0
.\rwa-cli.exe status --node http://127.0.0.1:8545

# Check block number on Node 1
.\rwa-cli.exe status --node http://127.0.0.1:8546
```

### Step 7 — Start the web dashboard (optional)

```powershell
.\scripts\start-dashboard.ps1
```

Then open: **http://localhost:3000**

### Step 8 — Stop the testnet when done

```powershell
.\scripts\stop-testnet.ps1
```

---

## 6. Method D — Individual Scripts (Fine-Grained Control)

Use these when you want to run specific parts of the workflow independently.

### Run the in-process testnet (Go, no separate compile step)

```powershell
go run scripts/run_testnet.go
```

This launches all 4 nodes in a single Go process (useful for debugging).

### Deploy ERC-3643 contracts to a running node

```powershell
# Deploy to default node (localhost:8545)
go run scripts/deploy_rwa.go -rpc http://127.0.0.1:8545

# Deploy with a custom private key
go run scripts/deploy_rwa.go -rpc http://127.0.0.1:8545 -key <YOUR_PRIVATE_KEY_HEX>

# Specify custom output path for the manifest
go run scripts/deploy_rwa.go -rpc http://127.0.0.1:8545 -out ./my_contracts.json
```

Output saves a manifest to `.chainrwa/deployed_contracts.json`:

```json
{
  "timestamp": "2026-10-28T08:50:00Z",
  "rpcURL": "http://127.0.0.1:8545",
  "deployer": "0xAbCd...",
  "identityRegistry": "0xAAA...",
  "complianceModule": "0xBBB...",
  "rwaToken": "0xCCC..."
}
```

### Run the compliance lifecycle scenario

```powershell
go run scripts/test_rwa_lifecycle.go -rpc http://127.0.0.1:8545
```

---

## 7. Using the `rwa-cli` Operator Tool

`rwa-cli` connects to any running ChainRWA node via JSON-RPC and displays human-readable state.

### Check node health and state

```powershell
.\rwa-cli.exe status --node http://127.0.0.1:8545
```

**Output includes:**
- Current block height
- Latest block hash
- Merkle state root (MPT)
- Connected P2P peers count
- Mempool transaction count

### Inspect a specific block

```powershell
# Inspect block #1
.\rwa-cli.exe inspect-block 1 --node http://127.0.0.1:8545

# Inspect the genesis block (#0)
.\rwa-cli.exe inspect-block 0 --node http://127.0.0.1:8545
```

**Output includes:**
- Block number, hash, parent hash
- Transactions root, state root
- List of all transactions with their hashes

### Check ERC-3643 token compliance status

```powershell
.\rwa-cli.exe rwa-status --node http://127.0.0.1:8545
```

**Output includes:**
- Token name and symbol (e.g., `US Treasury Bond RWA / rUSTB`)
- Total supply in circulation
- Issuer/administrator address
- Compliance module contract address
- Identity registry contract address

### Querying different validators

All commands support `--node` to target any of the 4 validators:

```powershell
.\rwa-cli.exe status --node http://127.0.0.1:8545   # Node 0
.\rwa-cli.exe status --node http://127.0.0.1:8546   # Node 1
.\rwa-cli.exe status --node http://127.0.0.1:8547   # Node 2
.\rwa-cli.exe status --node http://127.0.0.1:8548   # Node 3
```

---

## 8. JSON-RPC API Reference

ChainRWA exposes an **Ethereum-compatible JSON-RPC 2.0** HTTP server on each node.
You can query it with `curl`, Postman, or any Ethereum library (ethers.js, web3.py, etc.).

### Get current block number

```powershell
curl -X POST http://127.0.0.1:8545 `
  -H "Content-Type: application/json" `
  -d '{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}'
```

### Get block by number (genesis = `0x0`)

```powershell
curl -X POST http://127.0.0.1:8545 `
  -H "Content-Type: application/json" `
  -d '{"jsonrpc":"2.0","method":"eth_getBlockByNumber","params":["0x0",false],"id":1}'
```

### Get account balance

```powershell
curl -X POST http://127.0.0.1:8545 `
  -H "Content-Type: application/json" `
  -d '{"jsonrpc":"2.0","method":"eth_getBalance","params":["0xYOUR_ADDRESS","latest"],"id":1}'
```

### Get transaction receipt

```powershell
curl -X POST http://127.0.0.1:8545 `
  -H "Content-Type: application/json" `
  -d '{"jsonrpc":"2.0","method":"eth_getTransactionReceipt","params":["0xTX_HASH"],"id":1}'
```

### Get account nonce (transaction count)

```powershell
curl -X POST http://127.0.0.1:8545 `
  -H "Content-Type: application/json" `
  -d '{"jsonrpc":"2.0","method":"eth_getTransactionCount","params":["0xYOUR_ADDRESS","latest"],"id":1}'
```

### Verify multi-node state root parity (consensus check)

Run this in PowerShell to compare genesis state roots across all 4 nodes:

```powershell
$ports = @(8545, 8546, 8547, 8548)
$body = '{"jsonrpc":"2.0","method":"eth_getBlockByNumber","params":["0x0",false],"id":1}'

foreach ($port in $ports) {
    $resp = Invoke-RestMethod -Uri "http://127.0.0.1:$port" `
        -Method Post -ContentType "application/json" -Body $body
    Write-Host "Node ($port) state root: $($resp.result.stateRoot)"
}
```

All 4 nodes should return **identical** state roots — confirming 100% BFT consensus parity.

---

## 9. Deploying Smart Contracts (ERC-3643)

The ERC-3643 T-REX suite consists of 3 contracts deployed in order:

```
Step 1: IdentityRegistry  (standalone)
Step 2: ComplianceModule  (takes IdentityRegistry address as constructor arg)
Step 3: RWAToken          (takes ComplianceModule address as constructor arg)
```

### Using the deploy script

```powershell
# Ensure the testnet is running first, then:
go run scripts/deploy_rwa.go -rpc http://127.0.0.1:8545
```

### What the script does step by step:

1. Verifies RPC connectivity and prints deployer address + balance
2. Sends a deploy transaction for `IdentityRegistry` and waits for BFT finalization
3. Sends a deploy transaction for `ComplianceModule` (passes `IdentityRegistry` address)
4. Sends a deploy transaction for `RWAToken` named `"US Treasury Bond RWA"` (symbol `rUSTB`)
5. Saves a deployment manifest JSON to `.chainrwa/deployed_contracts.json`

### Expected output

```
================================================================================
       ChainRWA ERC-3643 Compliant Smart Contract Suite Deployment
================================================================================
• RPC URL      : http://127.0.0.1:8545
• Deployer     : 0xAbCd...
• Balance      : 1000000000000000000000 wei (1000 CRWA)
• Ledger Height: 3

[1/3] Deploying IdentityRegistry.sol...
  • Tx Submitted: 0x1a2b...
  • Awaiting finalization in BFT consensus block... DONE [Block #4]
  [OK] IdentityRegistry deployed at: 0xAAA...

[2/3] Deploying ComplianceModule.sol...
  [OK] ComplianceModule deployed at: 0xBBB...

[3/3] Deploying RWAToken.sol (ERC-3643 T-REX Asset Standard)...
  [OK] RWAToken (rUSTB) deployed at: 0xCCC...

================================================================================
                    DEPLOYMENT SUCCESSFUL - CONTRACT MANIFEST
================================================================================
• IdentityRegistry : 0xAAA...
• ComplianceModule : 0xBBB...
• RWAToken (rUSTB) : 0xCCC...
• Manifest Saved To: .chainrwa/deployed_contracts.json
================================================================================
```

---

## 10. Running the Compliance Lifecycle Test

This end-to-end test validates the full KYC -> Mint -> Transfer -> Freeze -> Recovery flow.

```powershell
go run scripts/test_rwa_lifecycle.go -rpc http://127.0.0.1:8545
```

### Lifecycle stages tested:

| Stage | Action | Expected Result |
|-------|--------|----------------|
| **1. KYC Registration** | Register Investor A and B in IdentityRegistry | Both marked verified |
| **2. Token Mint** | Issuer mints 1,000 rUSTB to Investor A | Balance confirmed |
| **3. Compliant Transfer** | Investor A sends tokens to KYC'd Investor B | Transfer succeeds |
| **4. Non-Compliant Block** | Transfer attempted to un-registered address | ComplianceModule reverts |
| **5. Account Freeze** | Admin freezes Investor A's account | Subsequent sends revert |
| **6. Lost-Key Recovery** | Clawback from frozen address to new safe address | Tokens recovered |

---

## 11. Running Tests and Benchmarks

### Full unit test suite

```powershell
go test ./...
```

### Verbose test output with timing

```powershell
go test ./... -v
```

### Smart contract unit tests only

```powershell
go test ./contracts/... -v
```

### Security and resilience hardening suite

```powershell
# 520+ tests: BFT fault injection, EVM fuzzing, DoS hardening (allow up to 10 mins)
go test ./test/... -v -timeout 10m
```

**What the security tests cover:**

| Test Category | Description |
|---------------|-------------|
| Byzantine equivocation | Double-voting validator attack simulation |
| State root forgery | Fraudulent state root injection into consensus |
| ERC-3643 attack probes | Unauthorized mint, freeze bypass, identity spoofing |
| Mempool DoS flood | 10,000 invalid transactions injected |
| Differential state fuzzing | 520+ txs verifying deterministic EVM execution |

### Benchmarks

```powershell
go test ./bench/... -bench=. -benchtime=10s
```

**Reference benchmark results (4-node cluster, 8-core machine):**

| Workload | Sustained TPS | Finality Latency | State Parity |
|----------|--------------|-----------------|-------------|
| Native Value Transfers | ~1,120 TPS | ~485 ms | 100% |
| ERC-3643 Token Transfers | ~562 TPS | ~520 ms | 100% |
| Compliance Sanction Updates | ~611 TPS | ~430 ms | 100% |
| Byzantine Fault (f=1) | Maintained | No disruption | Zero divergence |

---

## 12. Web Observability Dashboard

The built-in web dashboard provides real-time blockchain observability.

**URL:** `http://localhost:3000`

**Dashboard panels:**

- **Live Block Explorer** — real-time block height, hash, and state root across all nodes
- **Consensus Status** — BFT round tracking and quorum health visualization
- **Compliance Portal** — ERC-3643 token details, KYC registry, and sanctions list
- **Transaction Inspector** — search transactions by hash, address, or block number
- **Node Health Panel** — peer count, mempool depth, finality latency per node

### Running the dashboard standalone (no Docker required)

```powershell
.\scripts\start-dashboard.ps1
```

This serves the `web/` directory over HTTP on port `3000`.

---

## 13. Stopping the Network

### Docker Compose

```powershell
# Stop containers, keep volume data (for resuming later)
docker compose down

# Stop containers AND wipe all persistent chain data
docker compose down -v
```

### Native testnet (started with start-testnet.ps1)

```powershell
.\scripts\stop-testnet.ps1
```

### Kill all chainrwa processes manually

```powershell
Get-Process -Name "chainrwa" -ErrorAction SilentlyContinue | Stop-Process -Force
```

---

## 14. Troubleshooting

### go: command not found

Go is not installed or not in your `PATH`.

- Download from https://go.dev/dl/
- After installing, verify with `go version`
- Ensure `C:\Program Files\Go\bin` is in your system `PATH`

---

### Port already in use (listen tcp :8545: bind: address already in use)

Another process is occupying an RPC port. Find and kill it:

```powershell
# Find what's using port 8545
netstat -ano | findstr :8545

# Kill by PID
Stop-Process -Id <PID> -Force

# Or kill all chainrwa processes at once
Get-Process -Name "chainrwa" -ErrorAction SilentlyContinue | Stop-Process -Force
```

---

### Docker build fails

Ensure Docker Desktop is running and you have at least 2 GB of free disk space.

```powershell
# Force a clean rebuild
docker compose build --no-cache
docker compose up -d
```

---

### Testnet cluster failed to initialize

The nodes didn't respond within 25 seconds. Check the error logs:

```powershell
# For the demo script
Get-Content .chainrwa_cluster.log
Get-Content .chainrwa_cluster.err.log

# For the manual testnet
Get-Content .chainrwa\node0.log
Get-Content .chainrwa\node0_err.log
```

---

### rwa-cli shows zero block height

The testnet may still be initializing. Wait 5-10 seconds for peer discovery and BFT consensus to start producing blocks, then retry:

```powershell
Start-Sleep -Seconds 8
.\rwa-cli.exe status --node http://127.0.0.1:8545
```

---

### Contract deployment fails (unable to reach ChainRWA RPC)

Ensure a testnet node is listening on the target port before deploying:

```powershell
# Quick connectivity test
curl http://127.0.0.1:8545

# If no response, start the testnet first
.\scripts\start-testnet.ps1
```

---

### go test fails with compilation errors

Sync all module dependencies:

```powershell
go mod tidy
go mod download
go test ./...
```

---

## Quick Reference Card

```
+------------------------------+--------------------------------------+
|      ChainRWA Quick Reference                                       |
+------------------------------+--------------------------------------+
| Start (Docker)               | docker compose up -d --build         |
| Start (Demo Script)          | .\scripts\demo_defense.ps1           |
| Start (Manual)               | .\scripts\start-testnet.ps1          |
+------------------------------+--------------------------------------+
| Node 0 RPC                   | http://127.0.0.1:8545                |
| Node 1 RPC                   | http://127.0.0.1:8546                |
| Node 2 RPC                   | http://127.0.0.1:8547                |
| Node 3 RPC                   | http://127.0.0.1:8548                |
| Web Dashboard                | http://localhost:3000                |
+------------------------------+--------------------------------------+
| Check node status            | .\rwa-cli.exe status                 |
| Inspect block N              | .\rwa-cli.exe inspect-block <N>      |
| Check token compliance       | .\rwa-cli.exe rwa-status             |
+------------------------------+--------------------------------------+
| Deploy contracts             | go run scripts/deploy_rwa.go         |
| Run lifecycle test           | go run scripts/test_rwa_lifecycle.go |
| Run all unit tests           | go test ./...                        |
| Run security test suite      | go test ./test/... -timeout 10m      |
+------------------------------+--------------------------------------+
| Stop (Docker)                | docker compose down -v               |
| Stop (Native)                | .\scripts\stop-testnet.ps1           |
+------------------------------+--------------------------------------+
```
