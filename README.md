# ChainRWA: Layer-1 Blockchain for Compliant Real-World Asset Tokenization

[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat&logo=go)](https://golang.org)
[![Consensus](https://img.shields.io/badge/Consensus-HotStuff%20BFT-critical)](docs/FINAL_REPORT.md)
[![VM](https://img.shields.io/badge/Virtual%20Machine-Embedded%20EVM-purple)](core/vm/)
[![Standard](https://img.shields.io/badge/Standard-ERC--3643%20(T--REX)-success)](contracts/)
[![Tests](https://img.shields.io/badge/Test%20Suite-100%25%20Passing-brightgreen)](contracts/contracts_test.go)

ChainRWA is an independent, sovereign Layer-1 blockchain built from scratch in Go (Golang) engineered specifically for compliant institutional Real-World Asset (RWA) tokenization. It bridges deterministic HotStuff-inspired BFT consensus with canonical Ethereum Virtual Machine execution, high-throughput libp2p GossipSub networking, and an on-chain ERC-3643 regulatory compliance suite.

---

## Key Highlights

- **BFT Deterministic Finality:** HotStuff-inspired 3-phase pipelined consensus ($n = 3f + 1$, quorum $2f + 1$) guaranteeing sub-second, non-reorganizable transaction finality.
- **Embedded EVM Execution:** Canonical EVM interpreter (`go-ethereum/core/vm`) integrated via a custom Go `StateDB` adapter, providing 100% bytecode compatibility with Shanghai/Cancun opcodes (`PUSH0`, `MCOPY`).
- **Authenticated State Storage:** Deterministic Merkle Patricia Trie (MPT) layer over key-value persistence with cryptographic Keccak-256 node hashing and state root generation.
- **Peer-to-Peer Mesh:** Multi-node `go-libp2p` networking featuring Noise transport encryption, mplex multiplexing, and GossipSub pub-sub mesh message routing.
- **ERC-3643 Institutional Suite:** Native on-chain KYC/AML identity gating (`IdentityRegistry`), atomic compliance enforcement (`ComplianceModule`), administrative freeze, and lost-key recovery transfers (`RWAToken`).
- **Zero-MEV Mempool:** Strict account-nonce queue and FIFO gas priority scheduling preventing predatory front-running and sandwich attacks.

---

## Repository Structure

```
chainRWA/
├── cmd/
│   ├── chainrwa/           # Primary blockchain validator daemon
│   └── rwa-cli/            # Examiner inspection & status visualizer CLI
├── core/
│   ├── types/              # Block, Header, Transaction, Receipt, RLP primitives
│   ├── storage/            # Key-value storage abstractions (MemoryStore, Disk)
│   ├── state/              # Merkle Patricia Trie (MPT) authenticated state engine
│   ├── vm/                 # Embedded EVM processor & custom StateDB adapter
│   ├── mempool/            # Concurrent nonce-ordered transaction pool
│   └── consensus/          # HotStuff-inspired BFT state machine & Pacemaker
├── contracts/
│   ├── IIdentityRegistry.sol   # On-chain investor identity & claim registry
│   ├── IComplianceModule.sol   # Regulatory transfer gating & sanctions
│   ├── RWAToken.sol            # ERC-3643 compliant permissioned token
│   ├── artifacts.go            # Embedded ABIs and EVM deployment bytecodes
│   └── contracts_test.go       # Comprehensive smart contract unit tests
├── node/                   # Node coordinator assembling consensus, RPC, VM, and trie
├── p2p/                    # go-libp2p host, stream multiplexing, and GossipSub router
├── rpc/                    # Ethereum JSON-RPC 2.0 HTTP server
├── bench/                  # Empirical latency & throughput benchmark generator
├── scripts/
│   ├── demo_defense.sh     # One-click unattended POSIX defense demonstration
│   ├── demo_defense.ps1    # One-click unattended Windows PowerShell demonstration
│   ├── run_testnet.go      # In-process 4-node cluster coordinator
│   ├── deploy_rwa.go       # Automated ERC-3643 deployment script
│   └── test_rwa_lifecycle.go # End-to-end compliance scenario validation
└── docs/
    └── FINAL_REPORT.md     # Academic project report, proofs, and defense Q&A
```

---

## Quickstart & Defense Demonstration

### Prerequisites
- **Go:** Version 1.24+ installed
- **Operating System:** Linux, macOS, or Windows

### 1. Zero-Dependency Containerized Quickstart (Recommended for Evaluators)

Academic evaluators can spin up the full 4-node BFT cluster, observability dashboard, and automated compliance deployment with a single command without installing Go or local dependencies:

**On Linux / macOS:**
```bash
chmod +x scripts/evaluator_quickstart.sh
./scripts/evaluator_quickstart.sh
```

**On Windows (PowerShell):**
```powershell
.\scripts\evaluator_quickstart.ps1
```

Or directly via Docker Compose:
```bash
# Build multi-stage images and start the 4-node BFT cluster + Web Explorer
docker compose up -d --build

# Inspect running cluster containers
docker compose ps

# Access Web Observability & Compliance Portal
open http://localhost:3000
```

To clean up and reset persistent volume state:
```bash
docker compose down -v
```

### 2. One-Click Demonstration Harness (Native Go)

Alternatively, execute the local automated defense harness that runs the in-process testnet, executes genesis verification, deploys contracts, verifies compliance gating and recovery, simulates Byzantine faults, and displays node metrics:

**On Linux / macOS:**
```bash
chmod +x scripts/demo_defense.sh
./scripts/demo_defense.sh
```

**On Windows (PowerShell):**
```powershell
.\scripts\demo_defense.ps1
```

### 2. Manual Build & Unit Testing

Run the full automated test suite across all subsystems:
```bash
go test ./...
```

Compile the core binaries:
```bash
# Build daemon and operator CLI
go build -o chainrwa cmd/chainrwa/main.go
go build -o rwa-cli cmd/rwa-cli/main.go
```

### 3. Security & Resilience Hardening Suite
Execute the adversarial attack, BFT fault injection, differential state fuzzing, and mempool DoS hardening test suites:
```bash
go test ./test/... -v -timeout 10m
```
*Executes 520+ differential state fuzzing transactions, BFT Byzantine equivocation and state root forgery injection, ERC-3643 smart contract attack probes, and a 10,000 invalid transaction mempool flood.*

---

## Visualizer & Operator CLI (`rwa-cli`)

`rwa-cli` provides live command-line inspection for academic defense demonstrations:

### Query Node Health & State Parity
```bash
./rwa-cli status --node http://127.0.0.1:8545
```
*Output displays current block height, latest block hash, Merkle state root, connected P2P peers, and mempool transaction count.*

### Inspect Block Headers & Finality Proofs
```bash
./rwa-cli inspect-block 1 --node http://127.0.0.1:8545
```
*Output dumps block cryptographic hashes, parent hash, transactions root, state root, and transaction records.*

### Inspect ERC-3643 Asset & KYC Compliance Status
```bash
./rwa-cli rwa-status --node http://127.0.0.1:8545
```
*Output queries on-chain token name, symbol, total circulation, issuer administrator, compliance module address, and identity registry.*

---

## Empirical Benchmark Summary

Evaluated on an 8-core testbed across an isolated 4-node BFT cluster ($n=4, f=1$):

| Workload | Sustained TPS | Finality Latency (ms) | Multi-Node State Parity |
| :--- | :--- | :--- | :--- |
| **Native Value Transfers** | 1,120.4 TPS | 485 ms | 100.00% (0.00% Divergence) |
| **ERC-3643 Token Transfers** | 561.8 TPS | 520 ms | 100.00% (0.00% Divergence) |
| **Compliance Sanction Updates** | 610.5 TPS | 430 ms | 100.00% (0.00% Divergence) |
| **Byzantine Fault ($f=1$)** | Maintained | Continuous | Zero Liveness Disruption |

For formal proofs, detailed architecture diagrams, StateDB journal specifications, and the top 10 academic Viva defense Q&A, refer to [`docs/FINAL_REPORT.md`](docs/FINAL_REPORT.md).

---

## Academic Defense & License

This project was developed as a research and systems engineering implementation for compliant Real-World Asset infrastructure on blockchain architectures. Released under the [MIT License](LICENSE).
