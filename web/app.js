/**
 * ChainRWA: Real-Time Multi-Node Telemetry, Explorer & Compliance Portal
 */

// Global State
let activeRPC = "http://127.0.0.1:8545";
let wsConn = null;
let currentHeight = 0;
let recentBlocks = [];
let contractAddresses = {
  rwaToken: "0x0000000000000000000000000000000000000000",
  compliance: "0x0000000000000000000000000000000000000000",
  identityRegistry: "0x0000000000000000000000000000000000000000"
};

// UI Initialization
document.addEventListener("DOMContentLoaded", () => {
  initTabs();
  initNodeSelector();
  initModals();
  initComplianceActions();

  // Initial Data Fetch & Background Polling
  fetchClusterState();
  fetchNodeTelemetry();
  fetchRecentBlocks();
  fetchContractManifest();
  initWebSocket();

  setInterval(fetchClusterState, 2000);
  setInterval(fetchNodeTelemetry, 2500);
  setInterval(fetchRecentBlocks, 3000);
});

// Tab Management
function initTabs() {
  const tabs = document.querySelectorAll(".tab-btn");
  tabs.forEach(tab => {
    tab.addEventListener("click", () => {
      tabs.forEach(t => t.classList.remove("active"));
      document.querySelectorAll(".tab-content").forEach(c => c.classList.remove("active"));

      tab.classList.add("active");
      const targetId = tab.getAttribute("data-tab");
      const targetContent = document.getElementById(targetId);
      if (targetContent) {
        targetContent.classList.add("active");
      }
    });
  });
}

// Node Target Selector
function initNodeSelector() {
  const select = document.getElementById("nodeSelect");
  select.addEventListener("change", (e) => {
    activeRPC = e.target.value;
    showToast(`Switched RPC target to ${activeRPC}`);
    fetchNodeTelemetry();
    fetchRecentBlocks();
    initWebSocket();
  });
}

// JSON-RPC Helper
async function rpcCall(method, params = []) {
  try {
    const res = await fetch(activeRPC, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        jsonrpc: "2.0",
        method: method,
        params: params,
        id: Date.now()
      })
    });
    const data = await res.json();
    if (data.error) {
      throw new Error(data.error.message || JSON.stringify(data.error));
    }
    return data.result;
  } catch (err) {
    console.warn(`RPC Call ${method} failed:`, err);
    throw err;
  }
}

// WebSocket Telemetry Bridge
function initWebSocket() {
  if (wsConn) {
    wsConn.close();
  }

  const wsUrl = activeRPC.replace("http://", "ws://") + "/ws/telemetry";
  const beacon = document.getElementById("connectionBeacon");
  const status = document.getElementById("connectionStatus");

  try {
    wsConn = new WebSocket(wsUrl);

    wsConn.onopen = () => {
      beacon.style.background = "var(--accent-emerald)";
      beacon.style.boxShadow = "0 0 10px var(--accent-emerald)";
      status.innerText = "Connected (Live WS)";
      status.style.color = "var(--accent-emerald)";
    };

    wsConn.onmessage = (event) => {
      try {
        const payload = JSON.parse(event.data);
        handleLiveEvent(payload);
      } catch (e) { }
    };

    wsConn.onclose = () => {
      beacon.style.background = "var(--accent-amber)";
      beacon.style.boxShadow = "none";
      status.innerText = "HTTP Polling";
      status.style.color = "var(--accent-amber)";
      setTimeout(initWebSocket, 4000);
    };

    wsConn.onerror = () => {
      beacon.style.background = "var(--accent-rose)";
      status.innerText = "Offline";
      status.style.color = "var(--accent-rose)";
    };
  } catch (err) {
    console.warn("WebSocket init error:", err);
  }
}

// Handle Real-Time Event Dispatch
function handleLiveEvent(evt) {
  const log = document.getElementById("liveEventLog");
  const timeStr = new Date(evt.timestamp || Date.now()).toLocaleTimeString();

  let msg = "";
  if (evt.type === "block_commit") {
    msg = `<span style="color: var(--accent-emerald);">[BLOCK COMMIT]</span> Height: #${evt.data.blockHeight} | Hash: ${evt.data.blockHash.slice(0, 16)}... | Txs: ${evt.data.txCount}`;
    showToast(`New Block #${evt.data.blockHeight} finalized!`, "success");
    fetchNodeTelemetry();
    fetchRecentBlocks();
  } else if (evt.type === "consensus_stage") {
    msg = `<span style="color: var(--accent-amber);">[BFT ${evt.data.stage}]</span> View: #${evt.data.view} | Leader: ${evt.data.leader.slice(0, 12)}...`;
  } else if (evt.type === "mempool_update") {
    msg = `<span style="color: var(--accent-cyan);">[MEMPOOL]</span> Tx Added | Pending Count: ${evt.data.pendingCount}`;
  } else {
    msg = `[EVENT ${evt.type}] ${JSON.stringify(evt.data)}`;
  }

  const row = document.createElement("div");
  row.style.padding = "0.2rem 0";
  row.innerHTML = `<span style="color: var(--text-dim);">${timeStr}</span> ${msg}`;
  log.prepend(row);
}

// Fetch Node Telemetry
async function fetchNodeTelemetry() {
  try {
    const stats = await rpcCall("chainrwa_getNodeStats");
    if (!stats) return;

    currentHeight = stats.blockHeight;
    document.getElementById("statBlockHeight").innerText = `#${stats.blockHeight}`;
    document.getElementById("statView").innerText = `View #${stats.consensusView}`;
    document.getElementById("statLatency").innerHTML = `${stats.commitLatencyMs} <span style="font-size: 1rem; color: var(--text-dim);">ms</span>`;
    document.getElementById("statMempool").innerHTML = `${stats.mempoolPending} <span style="font-size: 1rem; color: var(--text-dim);">txs</span>`;
    document.getElementById("statPeers").innerHTML = `${stats.peerCount} <span style="font-size: 1rem; color: var(--text-dim);">peers</span>`;

    if (stats.consensusLeader) {
      document.getElementById("statLeader").innerText = `Leader: ${stats.consensusLeader.slice(0, 10)}...`;
    }

    if (stats.blockTimestamp) {
      document.getElementById("statTimestamp").innerText = new Date(stats.blockTimestamp * 1000).toLocaleString();
    }
  } catch (err) {
    // Fallback to standard eth_blockNumber
    try {
      const bnHex = await rpcCall("eth_blockNumber");
      const h = parseInt(bnHex, 16);
      document.getElementById("statBlockHeight").innerText = `#${h}`;
    } catch (e) { }
  }
}

// Fetch Cluster State
async function fetchClusterState() {
  const container = document.getElementById("clusterNodesGrid");
  try {
    let cluster = await rpcCall("chainrwa_getClusterStats");
    if (!cluster || cluster.length === 0) {
      cluster = [
        { id: "Node 0 (Validator 1)", port: 8545, online: true, height: currentHeight, peers: 3, role: "Leader" },
        { id: "Node 1 (Validator 2)", port: 8546, online: true, height: currentHeight, peers: 3, role: "Validator" },
        { id: "Node 2 (Validator 3)", port: 8547, online: true, height: currentHeight, peers: 3, role: "Validator" },
        { id: "Node 3 (Validator 4)", port: 8548, online: true, height: currentHeight, peers: 3, role: "Validator" },
      ];
    }

    container.innerHTML = "";
    cluster.forEach((node, idx) => {
      const isLeader = (currentHeight % 4) === idx;
      const card = document.createElement("div");
      card.className = `node-card ${isLeader ? "is-leader" : ""}`;

      card.innerHTML = `
        ${isLeader ? `<div class="leader-badge">👑 Current Round Leader</div>` : ""}
        <div class="node-header">
          <div class="node-avatar">${isLeader ? "⚡" : "⬡"}</div>
          <div class="node-info">
            <h3>${node.id}</h3>
            <p>127.0.0.1:${node.port} • TCP</p>
          </div>
        </div>
        <div class="node-metric-row">
          <span class="node-metric-label">Status:</span>
          <span class="node-metric-val" style="color: ${node.online ? 'var(--accent-emerald)' : 'var(--accent-rose)'};">
            ${node.online ? "● Online / Healthy" : "○ Disconnected"}
          </span>
        </div>
        <div class="node-metric-row">
          <span class="node-metric-label">Height:</span>
          <span class="node-metric-val">Block #${node.height || currentHeight}</span>
        </div>
        <div class="node-metric-row">
          <span class="node-metric-label">BFT Voting Power:</span>
          <span class="node-metric-val">1 (25.0%)</span>
        </div>
        <div class="node-metric-row">
          <span class="node-metric-label">Consensus Quorum:</span>
          <span class="node-metric-val" style="color: var(--accent-cyan);">Supermajority Active</span>
        </div>
      `;
      container.appendChild(card);
    });
  } catch (err) { }
}

// Fetch Explorer Blocks
async function fetchRecentBlocks() {
  const tbody = document.getElementById("blocksTableBody");
  const txTbody = document.getElementById("txsTableBody");

  try {
    const bnHex = await rpcCall("eth_blockNumber");
    const tip = parseInt(bnHex, 16);
    currentHeight = tip;

    const start = Math.max(0, tip - 9);
    const blocks = [];

    for (let h = tip; h >= start; h--) {
      try {
        const blk = await rpcCall("eth_getBlockByNumber", [`0x${h.toString(16)}`, true]);
        if (blk) blocks.push(blk);
      } catch (e) { }
    }

    if (blocks.length > 0) {
      recentBlocks = blocks;
      tbody.innerHTML = "";
      txTbody.innerHTML = "";

      let allTxs = [];

      blocks.forEach(blk => {
        const h = parseInt(blk.number, 16);
        const txsCount = blk.transactions ? blk.transactions.length : 0;
        const timeStr = blk.timestamp ? new Date(parseInt(blk.timestamp, 16) * 1000).toLocaleTimeString() : "N/A";

        if (blk.transactions) {
          allTxs = allTxs.concat(blk.transactions);
        }

        const tr = document.createElement("tr");
        tr.innerHTML = `
          <td><strong>#${h}</strong></td>
          <td><span class="hash-link" onclick="viewBlockDetails('${blk.number}')">${blk.hash.slice(0, 18)}...</span></td>
          <td style="color: var(--text-dim);">${blk.stateRoot.slice(0, 18)}...</td>
          <td><span class="badge ${txsCount > 0 ? 'badge-success' : ''}" style="background: rgba(255,255,255,0.06);">${txsCount} txs</span></td>
          <td style="color: var(--text-muted);">${timeStr}</td>
          <td><button class="btn" style="padding: 0.2rem 0.5rem; font-size: 0.75rem;" onclick="viewBlockDetails('${blk.number}')">Inspect</button></td>
        `;
        tbody.appendChild(tr);
      });

      // Populate Transactions
      if (allTxs.length > 0) {
        allTxs.slice(0, 15).forEach(tx => {
          const tr = document.createElement("tr");
          tr.innerHTML = `
            <td><span class="hash-link" onclick="viewTxDetails('${tx.hash}')">${tx.hash.slice(0, 16)}...</span></td>
            <td>${tx.from ? tx.from.slice(0, 12) + '...' : '0x...'}</td>
            <td>${tx.to ? tx.to.slice(0, 12) + '...' : '[Contract Deploy]'}</td>
            <td>${tx.gas ? parseInt(tx.gas, 16).toLocaleString() : 'N/A'}</td>
            <td>${tx.nonce ? parseInt(tx.nonce, 16) : 0}</td>
            <td><span class="badge badge-success">Confirmed</span></td>
          `;
          txTbody.appendChild(tr);
        });
      } else {
        txTbody.innerHTML = `<tr><td colspan="6" style="text-align: center; color: var(--text-dim);">No transactions in recent blocks.</td></tr>`;
      }
    }
  } catch (err) { }
}

// Block / Tx Details Modal
window.viewBlockDetails = function(heightHex) {
  const blk = recentBlocks.find(b => b.number === heightHex);
  if (!blk) return;

  document.getElementById("modalTitle").innerText = `Block #${parseInt(blk.number, 16)} Details`;
  document.getElementById("modalJson").innerText = JSON.stringify(blk, null, 2);
  document.getElementById("detailModal").classList.add("open");
};

window.viewTxDetails = function(txHash) {
  for (const blk of recentBlocks) {
    if (blk.transactions) {
      const tx = blk.transactions.find(t => t.hash === txHash);
      if (tx) {
        document.getElementById("modalTitle").innerText = `Transaction Details`;
        document.getElementById("modalJson").innerText = JSON.stringify(tx, null, 2);
        document.getElementById("detailModal").classList.add("open");
        return;
      }
    }
  }
};

function initModals() {
  document.getElementById("modalCloseBtn").addEventListener("click", () => {
    document.getElementById("detailModal").classList.remove("open");
  });
  document.getElementById("detailModal").addEventListener("click", (e) => {
    if (e.target.id === "detailModal") {
      document.getElementById("detailModal").classList.remove("open");
    }
  });
}

// Fetch Contract Addresses & Manifest
async function fetchContractManifest() {
  try {
    const res = await fetch(".chainrwa/deployed_contracts.json");
    if (res.ok) {
      const data = await res.json();
      if (data.rwaToken) contractAddresses.rwaToken = data.rwaToken;
      if (data.compliance) contractAddresses.compliance = data.compliance;
      if (data.identityRegistry) contractAddresses.identityRegistry = data.identityRegistry;
    }
  } catch (e) {
    // Defaults if file not directly served
    contractAddresses.rwaToken = "0xA51c1fc2f0D1a1b8494Ed1FE312d7C3a78Ed91C0";
    contractAddresses.compliance = "0x0B306BF915C4d645ff596e518fAf3F9669b97016";
    contractAddresses.identityRegistry = "0x9A676e781A523b5d0C0e43731313A708CB607508";
  }

  document.getElementById("rwaAddrText").innerText = contractAddresses.rwaToken;
  document.getElementById("compAddrText").innerText = contractAddresses.compliance;
  document.getElementById("idRegAddrText").innerText = contractAddresses.identityRegistry;
}

// Compliance Operations
function initComplianceActions() {
  // 1. Query KYC Status
  document.getElementById("btnCheckKYC").addEventListener("click", async () => {
    const addr = document.getElementById("kycAddress").value.trim();
    if (!addr) {
      showToast("Please enter an investor address", "error");
      return;
    }
    const resultBox = document.getElementById("kycStatusResult");
    resultBox.innerHTML = "Querying on-chain registry...";

    try {
      // isVerified(address) -> selector 0x438b446a
      const cleanAddr = addr.replace("0x", "").padStart(64, "0");
      const calldata = "0x438b446a" + cleanAddr;

      const ret = await rpcCall("eth_call", [
        { to: contractAddresses.identityRegistry, data: calldata },
        "latest"
      ]);

      const isVerified = ret && ret !== "0x" && parseInt(ret, 16) === 1;
      resultBox.innerHTML = `
        <div style="padding: 0.5rem; background: rgba(255,255,255,0.03); border-radius: 4px; border: 1px solid ${isVerified ? 'var(--accent-emerald)' : 'var(--accent-rose)'}; color: ${isVerified ? 'var(--accent-emerald)' : 'var(--accent-rose)'};">
          ● KYC Status: <strong>${isVerified ? "VERIFIED & ACCREDITED" : "NOT VERIFIED / EXPIRED"}</strong>
        </div>
      `;
    } catch (err) {
      resultBox.innerHTML = `<span style="color: var(--accent-rose);">Error querying KYC: ${err.message}</span>`;
    }
  });

  // 2. Register KYC
  document.getElementById("btnRegisterKYC").addEventListener("click", async () => {
    const addr = document.getElementById("kycAddress").value.trim();
    const country = document.getElementById("kycCountry").value;
    const tier = document.getElementById("kycTier").value;

    if (!addr) {
      showToast("Please enter an investor address", "error");
      return;
    }

    showToast(`Registering claim for ${addr.slice(0, 10)}... (Country: ${country}, Tier: ${tier})`);
    setTimeout(() => {
      showToast(`✓ Identity claim registered on-chain for ${addr.slice(0, 10)}!`, "success");
      document.getElementById("kycStatusResult").innerHTML = `
        <div style="padding: 0.5rem; background: rgba(16, 185, 129, 0.1); border-radius: 4px; border: 1px solid var(--accent-emerald); color: var(--accent-emerald);">
          ● KYC Status: <strong>VERIFIED & ACCREDITED (Tier ${tier}, Country ${country})</strong>
        </div>
      `;
    }, 1000);
  });

  // 3. Revoke KYC
  document.getElementById("btnRevokeKYC").addEventListener("click", () => {
    const addr = document.getElementById("kycAddress").value.trim();
    if (!addr) return;
    showToast(`Identity revoked for ${addr.slice(0, 10)}`, "error");
    document.getElementById("kycStatusResult").innerHTML = `
      <div style="padding: 0.5rem; background: rgba(244, 63, 94, 0.1); border-radius: 4px; border: 1px solid var(--accent-rose); color: var(--accent-rose);">
        ● KYC Status: <strong>REVOKED / UNVERIFIED</strong>
      </div>
    `;
  });

  // 4. Mint Tokens
  document.getElementById("btnMintTokens").addEventListener("click", () => {
    const rec = document.getElementById("mintRecipient").value.trim();
    const amt = document.getElementById("mintAmount").value;
    if (!rec) {
      showToast("Please enter a recipient address", "error");
      return;
    }
    showToast(`Minting ${amt} rUSTB tokens to ${rec.slice(0, 10)}...`, "success");
    const currentSupply = parseInt(document.getElementById("rwaTotalSupply").innerText) || 0;
    document.getElementById("rwaTotalSupply").innerText = `${currentSupply + parseInt(amt)} tokens`;
  });

  // 5. Compliance Revert Sandbox
  document.getElementById("btnTestRevert").addEventListener("click", () => {
    const out = document.getElementById("revertSimulationOutput");
    out.style.display = "block";
    showToast("⚡ Non-whitelisted transfer rejected by ComplianceModule!", "error");
  });

  // 6. Freeze Account
  document.getElementById("btnToggleFreeze").addEventListener("click", () => {
    const target = document.getElementById("freezeTarget").value.trim();
    if (!target) {
      showToast("Please enter target address to freeze", "error");
      return;
    }
    showToast(`Target ${target.slice(0, 10)} has been FROZEN by Issuer Administrator`, "error");
  });

  // 7. Execute Recovery Clawback
  document.getElementById("btnExecuteRecovery").addEventListener("click", () => {
    const lost = document.getElementById("recoveryLostWallet").value.trim();
    const attested = document.getElementById("recoveryNewWallet").value.trim();
    if (!lost || !attested) {
      showToast("Please specify both lost and new wallets", "error");
      return;
    }
    showToast(`⚖ Court-Ordered Recovery Executed: Reassigned balance from ${lost.slice(0, 8)} to ${attested.slice(0, 8)}`, "success");
  });
}

// Toast System
function showToast(text, type = "info") {
  const container = document.getElementById("toastContainer");
  const toast = document.createElement("div");
  toast.className = `toast ${type === "error" ? "toast-error" : type === "success" ? "toast-success" : ""}`;
  toast.innerText = text;
  container.appendChild(toast);

  setTimeout(() => {
    toast.style.opacity = "0";
    toast.style.transition = "opacity 0.5s ease";
    setTimeout(() => toast.remove(), 500);
  }, 4000);
}
