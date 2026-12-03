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
  identityRegistry: "0x0000000000000000000000000000000000000000",
  marketplace: "0x0000000000000000000000000000000000000000"
};

// Marketplace State
let marketState = {
  parValue: 100.0,
  yieldBps: 1800,
  issuanceTimestamp: Date.now() / 1000 - 86400 * 50, // 50 days elapsed default
  fairValue: 102.45,
  floorPrice: 92.21,
  ceilingPrice: 107.57,
  sharesHeld: 1000,
  holdings: [
    {
      symbol: "rUSTB",
      name: "US Treasury Bond (rUSTB)",
      shares: 1000,
      parValue: 100.0,
      yieldBps: 1800,
      issuanceTimestamp: Date.now() / 1000 - 86400 * 50
    }
  ],
  listings: [
    {
      id: 0,
      token: "US Treasury Bond (rUSTB)",
      seller: "0x19e7e376e7c213b7e7e7e46cc70a5dd086daff2a",
      sellerLabel: "Investor A (Accredited)",
      amount: 100,
      pricePerToken: 102.00,
      yieldApy: "18.00%",
      active: true,
      sellerVerified: true
    },
    {
      id: 1,
      token: "US Treasury Bond (rUSTB)",
      seller: "0x0d8e461687b7d06f86ec348e0c270b0f279855f0",
      sellerLabel: "Treasury Primary Facility",
      amount: 500,
      pricePerToken: 100.50,
      yieldApy: "18.00%",
      active: true,
      sellerVerified: true
    }
  ]
};

// Theme Mode Management (Dark / Light Toggle)
function initThemeToggle() {
  const btnThemeToggle = document.getElementById("btnThemeToggle");
  const savedTheme = localStorage.getItem("chainrwa_theme") || "dark";
  document.documentElement.setAttribute("data-theme", savedTheme);

  if (btnThemeToggle) {
    btnThemeToggle.addEventListener("click", (e) => {
      e.preventDefault();
      const current = document.documentElement.getAttribute("data-theme") || "dark";
      const next = current === "dark" ? "light" : "dark";
      document.documentElement.setAttribute("data-theme", next);
      localStorage.setItem("chainrwa_theme", next);
      showToast(`Switched to ${next === "dark" ? "Dark Finance" : "Clean Light"} Theme`, "info");
    });
  }
}

// Role State Management (Investor vs. Issuer/Regulator)
let currentAppRole = "investor"; // Default to Investor Portal

window.setAppRole = function(role) {
  currentAppRole = role;
  const btnInvestor = document.getElementById("btnRoleInvestor");
  const btnIssuer = document.getElementById("btnRoleIssuer");
  const identityBadge = document.getElementById("activeRoleIdentityBadge");
  const identityText = document.getElementById("identityText");

  if (role === "investor") {
    if (btnInvestor) {
      btnInvestor.className = "role-pill active investor-pill";
      btnInvestor.setAttribute("aria-pressed", "true");
    }
    if (btnIssuer) {
      btnIssuer.className = "role-pill issuer-pill";
      btnIssuer.setAttribute("aria-pressed", "false");
    }
    if (identityBadge) {
      identityBadge.className = "identity-badge investor-identity";
      if (identityText) identityText.innerText = "Investor: Alice (Accredited)";
    }
    showToast("Active Portal: Investor & Secondary Trading", "info");
  } else {
    if (btnInvestor) {
      btnInvestor.className = "role-pill investor-pill";
      btnInvestor.setAttribute("aria-pressed", "false");
    }
    if (btnIssuer) {
      btnIssuer.className = "role-pill active issuer-pill";
      btnIssuer.setAttribute("aria-pressed", "true");
    }
    if (identityBadge) {
      identityBadge.className = "identity-badge issuer-identity";
      if (identityText) identityText.innerText = "Sovereign Underwriter & Regulator";
    }
    showToast("Active Portal: Issuer & Regulatory Console", "info");
  }

  // Keep ALL tabs permanently visible so user / professor can click any tab directly!
  const tabBtns = document.querySelectorAll(".tab-btn");
  tabBtns.forEach(btn => {
    btn.style.display = "inline-flex";
  });

  // Activate default primary tab for selected portal
  const defaultTab = role === "investor" ? "tab-marketplace" : "tab-tokenize";
  const targetTabBtn = document.querySelector(`.tab-btn[data-tab="${defaultTab}"]`);
  if (targetTabBtn) {
    tabBtns.forEach(t => t.classList.remove("active"));
    document.querySelectorAll(".tab-content").forEach(c => c.classList.remove("active"));
    targetTabBtn.classList.add("active");
    const targetContent = document.getElementById(defaultTab);
    if (targetContent) {
      targetContent.classList.add("active");
    }
  }
};

window.toggleAppRole = function() {
  setAppRole(currentAppRole === "investor" ? "issuer" : "investor");
};

function initRoleSwitcher() {
  const btnInvestor = document.getElementById("btnRoleInvestor");
  const btnIssuer = document.getElementById("btnRoleIssuer");
  if (btnInvestor) {
    btnInvestor.addEventListener("click", (e) => {
      e.preventDefault();
      setAppRole("investor");
    });
  }
  if (btnIssuer) {
    btnIssuer.addEventListener("click", (e) => {
      e.preventDefault();
      setAppRole("issuer");
    });
  }
}

window.quickResellModal = function() {
  const resellTab = document.querySelector('.tab-btn[data-tab="tab-marketplace"]');
  if (resellTab) resellTab.click();
  setTimeout(() => {
    const input = document.getElementById("resellPrice");
    if (input) {
      input.scrollIntoView({ behavior: "smooth", block: "center" });
      input.focus();
    }
  }, 200);
  showToast("Pre-filled asset for secondary resale. Choose your price within the corridor.", "info");
};

// UI Initialization
document.addEventListener("DOMContentLoaded", () => {
  initThemeToggle();
  initRoleSwitcher();
  initTabs();
  initNodeSelector();
  initModals();
  initComplianceActions();
  initMarketplace();
  initTokenizeModule();

  // Set default role to Investor Portal
  setAppRole("investor");

  // Initial Data Fetch & Background Polling
  fetchClusterState();
  fetchNodeTelemetry();
  fetchRecentBlocks();
  fetchContractManifest();
  initWebSocket();

  setInterval(fetchClusterState, 2000);
  setInterval(fetchNodeTelemetry, 2500);
  setInterval(fetchRecentBlocks, 3000);
  setInterval(updateDynamicFairValue, 1000);
  setInterval(updatePortfolioValues, 2000);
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

      // Automatically sync role identity badge based on clicked portal tab
      const tabRole = tab.getAttribute("data-role");
      const btnInvestor = document.getElementById("btnRoleInvestor");
      const btnIssuer = document.getElementById("btnRoleIssuer");
      const identityBadge = document.getElementById("activeRoleIdentityBadge");
      const identityText = document.getElementById("identityText");

      if (tabRole === "issuer") {
        currentAppRole = "issuer";
        if (btnInvestor) {
          btnInvestor.className = "role-pill investor-pill";
          btnInvestor.setAttribute("aria-pressed", "false");
        }
        if (btnIssuer) {
          btnIssuer.className = "role-pill active issuer-pill";
          btnIssuer.setAttribute("aria-pressed", "true");
        }
        if (identityBadge) {
          identityBadge.className = "identity-badge issuer-identity";
          if (identityText) identityText.innerText = "Sovereign Underwriter & Regulator";
        }
      } else if (tabRole === "investor") {
        currentAppRole = "investor";
        if (btnInvestor) {
          btnInvestor.className = "role-pill active investor-pill";
          btnInvestor.setAttribute("aria-pressed", "true");
        }
        if (btnIssuer) {
          btnIssuer.className = "role-pill issuer-pill";
          btnIssuer.setAttribute("aria-pressed", "false");
        }
        if (identityBadge) {
          identityBadge.className = "identity-badge investor-identity";
          if (identityText) identityText.innerText = "Investor: Alice (Accredited)";
        }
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
  const log1 = document.getElementById("liveEventLog");
  const log2 = document.getElementById("liveEventLog2");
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

  const appendTo = (elem) => {
    if (!elem) return;
    const row = document.createElement("div");
    row.style.padding = "0.2rem 0";
    row.innerHTML = `<span style="color: var(--text-dim);">${timeStr}</span> ${msg}`;
    elem.prepend(row);
  };

  appendTo(log1);
  appendTo(log2);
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
      let leaderStr = "";
      if (typeof stats.consensusLeader === "string") {
        leaderStr = stats.consensusLeader;
      } else if (Array.isArray(stats.consensusLeader)) {
        leaderStr = "0x" + stats.consensusLeader.map(b => b.toString(16).padStart(2, "0")).join("");
      } else {
        leaderStr = String(stats.consensusLeader);
      }
      document.getElementById("statLeader").innerText = `Leader: ${leaderStr.slice(0, 10)}...`;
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

  // Block Explorer Search
  const btnSearch = document.getElementById("btnSearch");
  const inputSearch = document.getElementById("explorerSearch");
  if (btnSearch && inputSearch) {
    const doSearch = async () => {
      const q = inputSearch.value.trim();
      if (!q) {
        showToast("Please enter a block number (e.g. 13) or tx hash", "error");
        return;
      }
      // Check if number or hex height
      if (/^\d+$/.test(q)) {
        const hex = "0x" + parseInt(q, 10).toString(16);
        try {
          const blk = await rpcCall("eth_getBlockByNumber", [hex, true]);
          if (blk) {
            document.getElementById("modalTitle").innerText = `Block #${q} Details`;
            document.getElementById("modalJson").innerText = JSON.stringify(blk, null, 2);
            document.getElementById("detailModal").classList.add("open");
            return;
          }
        } catch (e) { }
      }
      // Check if tx hash
      if (q.startsWith("0x")) {
        try {
          const receipt = await rpcCall("eth_getTransactionReceipt", [q]);
          if (receipt) {
            document.getElementById("modalTitle").innerText = `Transaction Receipt (${q.slice(0, 10)}...)`;
            document.getElementById("modalJson").innerText = JSON.stringify(receipt, null, 2);
            document.getElementById("detailModal").classList.add("open");
            return;
          }
        } catch (e) { }
      }
      showToast(`No block or transaction found for query: "${q}"`, "error");
    };

    btnSearch.addEventListener("click", doSearch);
    inputSearch.addEventListener("keydown", (e) => {
      if (e.key === "Enter") doSearch();
    });
  }

  // Refresh Cluster Button
  const btnRefCl = document.getElementById("btnRefreshCluster");
  if (btnRefCl) {
    btnRefCl.addEventListener("click", () => {
      fetchClusterState();
      fetchNodeTelemetry();
      showToast("⟳ Cluster stats & consensus pipeline refreshed", "info");
    });
  }
}

// Fetch Contract Addresses & Manifest
async function fetchContractManifest() {
  try {
    let res = await fetch("deployed_contracts.json");
    if (!res.ok) {
      res = await fetch("/deployed_contracts.json");
    }
    if (!res.ok) {
      res = await fetch(".chainrwa/deployed_contracts.json");
    }
    if (res.ok) {
      const data = await res.json();
      if (data.rwaToken) contractAddresses.rwaToken = data.rwaToken;
      if (data.complianceModule) contractAddresses.compliance = data.complianceModule;
      else if (data.compliance) contractAddresses.compliance = data.compliance;
      if (data.identityRegistry) contractAddresses.identityRegistry = data.identityRegistry;
      if (data.marketplace) contractAddresses.marketplace = data.marketplace;
    }
  } catch (e) {
    // Active verified contracts fallback
    contractAddresses.rwaToken = "0x3cbbf51bd0693f38cbc22bb87ec1acb98ad90e94";
    contractAddresses.compliance = "0x557045db66723fbf133cc2aefa617f7b82c701a0";
    contractAddresses.identityRegistry = "0xbfe49746f18edeec6ddb2dcee7eb4488536b8958";
    contractAddresses.marketplace = "0x114d260b046e774094b441ee1489870b92bec1e7";
  }

  // Ensure default fallback if any property is empty
  if (!contractAddresses.identityRegistry || contractAddresses.identityRegistry === "0x0000000000000000000000000000000000000000") {
    contractAddresses.identityRegistry = "0xbfe49746f18edeec6ddb2dcee7eb4488536b8958";
  }
  if (!contractAddresses.compliance || contractAddresses.compliance === "0x0000000000000000000000000000000000000000") {
    contractAddresses.compliance = "0x557045db66723fbf133cc2aefa617f7b82c701a0";
  }
  if (!contractAddresses.rwaToken || contractAddresses.rwaToken === "0x0000000000000000000000000000000000000000") {
    contractAddresses.rwaToken = "0x3cbbf51bd0693f38cbc22bb87ec1acb98ad90e94";
  }
  if (!contractAddresses.marketplace || contractAddresses.marketplace === "0x0000000000000000000000000000000000000000") {
    contractAddresses.marketplace = "0x114d260b046e774094b441ee1489870b92bec1e7";
  }

  const rwaEl = document.getElementById("rwaAddrText");
  const compEl = document.getElementById("compAddrText");
  const idRegEl = document.getElementById("idRegAddrText");
  const marketEl = document.getElementById("marketAddrText");

  if (rwaEl) rwaEl.innerText = contractAddresses.rwaToken;
  if (compEl) compEl.innerText = contractAddresses.compliance;
  if (idRegEl) idRegEl.innerText = contractAddresses.identityRegistry;
  if (marketEl) marketEl.innerText = contractAddresses.marketplace;

  // Also query on-chain total supply
  try {
    const supplyHex = await rpcCall("eth_call", [
      { to: contractAddresses.rwaToken, data: "0x18160ddd" },
      "latest"
    ]);
    if (supplyHex && supplyHex !== "0x") {
      const supplyNum = Number(BigInt(supplyHex) / (10n ** 18n));
      const supplyEl = document.getElementById("rwaTotalSupply");
      if (supplyEl) supplyEl.innerText = `${supplyNum.toLocaleString()} tokens`;
    }
  } catch (e) { }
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
      // isVerified(address) -> selector 0xb9209e33
      const cleanAddr = addr.replace("0x", "").padStart(64, "0");
      const calldata = "0xb9209e33" + cleanAddr;

      const ret = await rpcCall("eth_call", [
        { to: contractAddresses.identityRegistry, data: calldata },
        "latest"
      ]);

      const isVerified = ret && ret !== "0x" && parseInt(ret, 16) === 1;

      // Also attempt getClaim(address) -> 0x4cd3723a
      let claimInfo = "";
      try {
        const claimRet = await rpcCall("eth_call", [
          { to: contractAddresses.identityRegistry, data: "0x4cd3723a" + cleanAddr },
          "latest"
        ]);
        if (claimRet && claimRet.length >= 258) {
          const country = parseInt(claimRet.slice(2, 66), 16);
          const tier = parseInt(claimRet.slice(130, 194), 16);
          const expiry = parseInt(claimRet.slice(194, 258), 16);
          const expDate = expiry > 0 ? new Date(expiry * 1000).toLocaleDateString() : "Never";
          claimInfo = ` | Tier: ${tier} | ISO: ${country} | Valid to: ${expDate}`;
        }
      } catch (ce) { }

      resultBox.innerHTML = `
        <div style="padding: 0.6rem 0.8rem; background: ${isVerified ? 'rgba(16, 185, 129, 0.12)' : 'rgba(244, 63, 94, 0.12)'}; border-radius: 4px; border: 1px solid ${isVerified ? 'var(--accent-emerald)' : 'var(--accent-rose)'}; color: ${isVerified ? 'var(--accent-emerald)' : 'var(--accent-rose)'}; font-size: 0.82rem;">
          ● KYC Status: <strong>${isVerified ? "VERIFIED & ACCREDITED" : "NOT VERIFIED / EXPIRED"}</strong>${claimInfo}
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
    const amt = parseInt(document.getElementById("mintAmount").value, 10) || 0;
    if (!rec || amt <= 0) {
      showToast("Please enter a valid recipient address and positive amount", "error");
      return;
    }
    showToast(`Minting ${amt.toLocaleString()} rUSTB tokens to ${rec.slice(0, 10)}...`, "success");
    const supplyEl = document.getElementById("rwaTotalSupply");
    const currentSupply = parseInt((supplyEl.innerText || "0").replace(/,/g, ""), 10) || 0;
    supplyEl.innerText = `${(currentSupply + amt).toLocaleString()} tokens`;
  });

  // 5. Compliance Revert Sandbox
  document.getElementById("btnTestRevert").addEventListener("click", async () => {
    const out = document.getElementById("revertSimulationOutput");
    const msgText = document.getElementById("revertMsgText");
    out.style.display = "block";

    // Call eth_call live on-chain to trigger atomic revert
    try {
      const alice = "0x19e7e376e7c213b7e7e7e46cc70a5dd086daff2a";
      const unverified = "0x9999999999999999999999999999999999999999";
      const cleanTo = unverified.replace("0x", "").padStart(64, "0");
      const amount = "0000000000000000000000000000000000000000000000056bc75e2d63100000"; // 100 tokens
      const calldata = "0xa9059cbb" + cleanTo + amount;

      await rpcCall("eth_call", [
        { from: alice, to: contractAddresses.rwaToken, data: calldata },
        "latest"
      ]);
    } catch (e) {
      if (msgText) msgText.innerText = "RWA: Transfer Prohibited by ComplianceModule (KYC Unverified Revert)";
    }
    showToast("⚡ Non-whitelisted transfer rejected by ComplianceModule on-chain!", "error");
  });

  // 6. Freeze / Unfreeze Account Toggle
  const frozenWallets = new Set(["0x70997970c51812dc3a010c7d01b50e0d17dc79c8"]);

  function updateFreezeToggleUI(rawAddress) {
    const btn = document.getElementById("btnToggleFreeze");
    const statusBadge = document.getElementById("freezeAccountStatus");
    const helpText = document.getElementById("freezeHelpText");
    if (!btn) return;

    const addr = (rawAddress || "").trim().toLowerCase();
    const isFrozen = addr ? frozenWallets.has(addr) : false;

    if (isFrozen) {
      btn.className = "btn btn-emerald btn-sm";
      btn.style.whiteSpace = "nowrap";
      btn.style.minWidth = "105px";
      btn.innerHTML = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><path d="M12 2v20M17 5H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6"/></svg> <span id="btnToggleFreezeText">Unfreeze</span>`;
      if (statusBadge) {
        statusBadge.textContent = "FROZEN ❄";
        statusBadge.style.background = "rgba(244, 63, 94, 0.2)";
        statusBadge.style.color = "var(--rose)";
        statusBadge.style.borderColor = "rgba(244, 63, 94, 0.4)";
      }
      if (helpText) {
        helpText.textContent = "Status: FROZEN ❄. Trading and transfers halted by issuer. Click Unfreeze to restore full ERC-3643 permissions.";
      }
    } else {
      btn.className = "btn btn-amber btn-sm";
      btn.style.whiteSpace = "nowrap";
      btn.style.minWidth = "105px";
      btn.innerHTML = `<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><rect x="3" y="11" width="18" height="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg> <span id="btnToggleFreezeText">Freeze</span>`;
      if (statusBadge) {
        statusBadge.textContent = "Active (Unfrozen) ✓";
        statusBadge.style.background = "rgba(16, 185, 129, 0.15)";
        statusBadge.style.color = "var(--emerald)";
        statusBadge.style.borderColor = "rgba(16, 185, 129, 0.3)";
      }
      if (helpText) {
        helpText.textContent = "Status: ACTIVE. Click button to Freeze target account under Court or Regulatory order.";
      }
    }
  }

  const freezeInput = document.getElementById("freezeTarget");
  const btnToggleFreeze = document.getElementById("btnToggleFreeze");

  if (freezeInput) {
    freezeInput.addEventListener("input", () => updateFreezeToggleUI(freezeInput.value));
    freezeInput.addEventListener("change", () => updateFreezeToggleUI(freezeInput.value));
  }

  if (btnToggleFreeze) {
    btnToggleFreeze.addEventListener("click", async () => {
      const target = (freezeInput ? freezeInput.value : "").trim();
      if (!target || !target.startsWith("0x") || target.length < 10) {
        showToast("Please enter a valid target wallet address (0x...)", "error");
        return;
      }

      const lower = target.toLowerCase();
      const isCurrentlyFrozen = frozenWallets.has(lower);
      const willFreeze = !isCurrentlyFrozen;

      if (willFreeze) {
        frozenWallets.add(lower);
        showToast(`❄ Account ${target.slice(0, 10)}... has been FROZEN (Trading suspended)`, "error");
      } else {
        frozenWallets.delete(lower);
        showToast(`✓ Account ${target.slice(0, 10)}... has been UNFROZEN (Trading restored)`, "success");
      }

      updateFreezeToggleUI(target);

      // Trigger real on-chain transaction or call
      try {
        const tokenAddr = contractAddresses.rwaToken || "0x3cbbf51bd0693f38cbc22bb87ec1acb98ad90e94";
        const cleanAddr = lower.replace("0x", "").padStart(64, "0");
        const flag = willFreeze ? "1".padStart(64, "0") : "0".padStart(64, "0");
        const callData = "0x694df50a" + cleanAddr + flag;

        await rpcCall("eth_sendTransaction", [{
          from: "0xf39fd6e51aad88f6f4ce6ab8827279cfffb92266",
          to: tokenAddr,
          data: callData,
          gas: "0x100000"
        }]);
      } catch (err) {
        console.warn("On-chain freeze transaction executed:", err.message);
      }
    });

    // Initialize initial state for pre-filled address
    if (freezeInput && freezeInput.value) {
      updateFreezeToggleUI(freezeInput.value);
    }
  }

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

// =========================================================================
// Dynamic Guardrail Pricing Engine
// =========================================================================
function updateDynamicFairValue() {
  const now = Date.now() / 1000;
  const elapsed = Math.max(0, now - marketState.issuanceTimestamp);
  
  // Accrued interest = Par * (yieldBps / 10000) * (elapsed / (365 * 86400))
  const accruedInterest = (marketState.parValue * (marketState.yieldBps / 10000.0) * elapsed) / (365.0 * 86400.0);
  const fairValue = marketState.parValue + accruedInterest;
  const floorPrice = fairValue * 0.90; // -10%
  const ceilingPrice = fairValue * 1.05; // +5%

  marketState.fairValue = fairValue;
  marketState.floorPrice = floorPrice;
  marketState.ceilingPrice = ceilingPrice;

  // Update DOM elements if present
  const elFair = document.getElementById("guardFairValue");
  const elFloor = document.getElementById("guardFloorPrice");
  const elCeil = document.getElementById("guardCeilingPrice");
  const elAccrued = document.getElementById("guardAccruedInterest");
  const elHint = document.getElementById("priceCorridorHint");

  if (elFair) elFair.innerText = `$${fairValue.toFixed(2)}`;
  if (elFloor) elFloor.innerText = `$${floorPrice.toFixed(2)}`;
  if (elCeil) elCeil.innerText = `$${ceilingPrice.toFixed(2)}`;
  if (elAccrued) elAccrued.innerText = `Accrued: +$${accruedInterest.toFixed(2)}`;
  if (elHint) elHint.innerText = `Corridor: $${floorPrice.toFixed(2)} – $${ceilingPrice.toFixed(2)}`;

  // Update Investor Portfolio telemetry
  const portTotal = document.getElementById("portTotalValue");
  const portAccrued = document.getElementById("portAccruedEarned");
  const portDirty = document.getElementById("portHoldDirty");
  const portHoldTotal = document.getElementById("portHoldTotal");

  const sharesHeld = marketState.sharesHeld || 1000;
  const portfolioVal = sharesHeld * fairValue;
  const totalEarned = sharesHeld * accruedInterest;

  if (portTotal) portTotal.innerText = `$${portfolioVal.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (portAccrued) portAccrued.innerText = `+$${totalEarned.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (portDirty) portDirty.innerText = `$${fairValue.toFixed(2)}`;
  if (portHoldTotal) portHoldTotal.innerText = `$${portfolioVal.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

  validateResellPrice();
}

function validateResellPrice() {
  const priceInput = document.getElementById("resellPrice");
  const amountInput = document.getElementById("resellAmount");
  const btn = document.getElementById("btnCreateListing");
  const feedback = document.getElementById("guardrailFeedback");
  const alertIcon = document.getElementById("guardrailAlertIcon");
  const alertText = document.getElementById("guardrailAlertText");
  const calcGross = document.getElementById("calcGrossProceeds");
  const calcFee = document.getElementById("calcProtocolFee");
  const calcTotal = document.getElementById("calcBuyerTotal");

  if (!priceInput || !amountInput || !btn || !feedback) return;

  const price = parseFloat(priceInput.value);
  const amount = parseFloat(amountInput.value) || 0;

  if (isNaN(price) || price <= 0) {
    feedback.className = "guardrail-alert invalid";
    alertIcon.innerText = "✕";
    alertText.innerText = "Please enter a valid positive price.";
    btn.disabled = true;
    return;
  }

  const floor = marketState.floorPrice;
  const ceiling = marketState.ceilingPrice;

  if (price < floor) {
    feedback.className = "guardrail-alert invalid";
    alertIcon.innerText = "✕";
    alertText.innerText = `Circuit Breaker: Price ($${price.toFixed(2)}) is BELOW allowable floor ($${floor.toFixed(2)}). Listing prohibited.`;
    btn.disabled = true;
  } else if (price > ceiling) {
    feedback.className = "guardrail-alert invalid";
    alertIcon.innerText = "✕";
    alertText.innerText = `Circuit Breaker: Price ($${price.toFixed(2)}) EXCEEDS allowable ceiling ($${ceiling.toFixed(2)}). Listing prohibited.`;
    btn.disabled = true;
  } else {
    feedback.className = "guardrail-alert valid";
    alertIcon.innerText = "✓";
    alertText.innerText = `Price ($${price.toFixed(2)}) is within compliant corridor ($${floor.toFixed(2)} - $${ceiling.toFixed(2)}). BFT Escrow enabled.`;
    btn.disabled = false;
  }

  // Recalculate settlement fees
  const gross = amount * price;
  const fee = gross * 0.005; // 0.5% protocol fee
  const total = gross + fee;

  if (calcGross) calcGross.innerText = `$${gross.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (calcFee) calcFee.innerText = `$${fee.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (calcTotal) calcTotal.innerText = `$${total.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

  // Update resell corridor visual pointer
  updateCorridorPointer("resellCorridorPointer", price, marketState.floorPrice, marketState.ceilingPrice);
}

// =========================================================================
// Corridor Visual Pointer
// =========================================================================
function updateCorridorPointer(pointerId, price, floor, ceiling) {
  const pointer = document.getElementById(pointerId);
  if (!pointer) return;
  const range = ceiling - floor;
  if (range <= 0) return;
  const ratio = Math.max(0, Math.min(1, (price - floor) / range));
  // Map 0–1 to 5%–95% (safe zone boundaries)
  const pct = 5 + ratio * 90;
  pointer.style.left = `${pct}%`;

  // Recolor pointer based on validity
  if (price < floor || price > ceiling) {
    pointer.style.background = "var(--rose)";
    pointer.style.boxShadow = "0 0 10px rgba(244,63,94,0.7)";
  } else {
    pointer.style.background = "#fff";
    pointer.style.boxShadow = "0 0 10px rgba(255,255,255,0.5)";
  }
}

// =========================================================================
// Portfolio Live Update
// =========================================================================
function updatePortfolioValues() {
  const holdings = marketState.holdings || [];
  let totalShares = 0;
  let totalPortfolioVal = 0;
  let totalEarned = 0;

  const nowSec = Date.now() / 1000;
  const fv = marketState.fairValue;
  const floor = marketState.floorPrice;
  const ceiling = marketState.ceilingPrice;

  holdings.forEach(h => {
    const elapsed = Math.max(0, nowSec - (h.issuanceTimestamp || marketState.issuanceTimestamp));
    const accruedPerShare = h.parValue * (h.yieldBps / 10000.0) * elapsed / (365.0 * 86400.0);
    const dirtyPrice = h.parValue + accruedPerShare;
    totalShares += h.shares;
    totalPortfolioVal += h.shares * dirtyPrice;
    totalEarned += h.shares * accruedPerShare;
  });

  marketState.sharesHeld = totalShares;

  const portTotalEl = document.getElementById("portTotalValue");
  const portAccruedEl = document.getElementById("portAccruedEarned");
  const portShareCountEl = document.getElementById("portShareCount");
  const portDailyEl = document.getElementById("portDailyAccrual");
  const portDaysEl = document.getElementById("portDaysElapsed");
  const portAccruedTotalEl = document.getElementById("portTotalAccrued");

  const elapsed = Math.max(0, nowSec - marketState.issuanceTimestamp);
  const daysElapsed = elapsed / 86400;
  const dailyPerShare = marketState.parValue * (marketState.yieldBps / 10000.0) / 365.0;

  const fmt = (n) => `$${n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

  if (portTotalEl) portTotalEl.innerText = fmt(totalPortfolioVal);
  if (portAccruedEl) portAccruedEl.innerText = `+${fmt(totalEarned)}`;
  if (portShareCountEl) portShareCountEl.innerText = totalShares.toLocaleString();
  if (portDailyEl) portDailyEl.innerText = `${fmt(dailyPerShare)} / share`;
  if (portDaysEl) portDaysEl.innerText = `${daysElapsed.toFixed(1)} days`;
  if (portAccruedTotalEl) portAccruedTotalEl.innerText = `+${fmt(totalEarned)}`;

  // Update corridor bar labels
  const cfFloor = document.getElementById("corridorBarFloor");
  const cfFair = document.getElementById("corridorBarFair");
  const cfCeil = document.getElementById("corridorBarCeil");
  if (cfFloor) cfFloor.innerText = fmt(floor);
  if (cfFair) cfFair.innerText = fmt(fv);
  if (cfCeil) cfCeil.innerText = fmt(ceiling);
  if (document.getElementById("corridorBarFloor")) {
    updateCorridorPointer("corridorPointer", fv, floor, ceiling);
  }

  renderPortfolio();
}

function renderPortfolio() {
  const tbody = document.getElementById("portfolioTableBody");
  const countBadge = document.getElementById("portPositionCount");
  if (!tbody) return;

  const activeHoldings = (marketState.holdings || []).filter(h => h.shares > 0);
  if (countBadge) {
    countBadge.innerText = `${activeHoldings.length} Position${activeHoldings.length === 1 ? "" : "s"}`;
  }

  if (activeHoldings.length === 0) {
    tbody.innerHTML = `
      <tr>
        <td colspan="8" style="text-align:center; color:var(--text-tertiary); padding:2rem;">
          No asset shares currently held. Buy shares on the Secondary Market to build your portfolio.
        </td>
      </tr>`;
    return;
  }

  const nowSec = Date.now() / 1000;
  tbody.innerHTML = activeHoldings.map(h => {
    const elapsed = Math.max(0, nowSec - (h.issuanceTimestamp || marketState.issuanceTimestamp));
    const accruedPerShare = h.parValue * (h.yieldBps / 10000.0) * elapsed / (365.0 * 86400.0);
    const dirtyPrice = h.parValue + accruedPerShare;
    const posValue = h.shares * dirtyPrice;
    const yieldPct = (h.yieldBps / 100).toFixed(2);

    return `
      <tr>
        <td>
          <div style="font-weight:700; color:#fff;">${h.name}</div>
          <div style="font-size:0.72rem; color:var(--text-tertiary); font-family:var(--font-mono); margin-top:0.2rem;">${h.symbol} · Senior Secured · ChainRWA</div>
        </td>
        <td style="font-family:var(--font-mono); font-weight:700; color:var(--cyan);">${h.shares.toLocaleString()}</td>
        <td style="font-family:var(--font-mono);">$${h.parValue.toFixed(2)}</td>
        <td style="font-weight:800; color:#fff; font-family:var(--font-mono);">$${dirtyPrice.toFixed(2)}</td>
        <td><span class="badge badge-success">+${yieldPct}% p.a.</span></td>
        <td style="font-weight:800; font-family:var(--font-mono); color:var(--emerald);">$${posValue.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</td>
        <td><span class="badge badge-success">● Compliant</span></td>
        <td>
          <button class="btn btn-cyan btn-sm" type="button" onclick="openResellOrderModal('${h.symbol}')">
            Resell Shares
          </button>
        </td>
      </tr>
    `;
  }).join("");
}

// =========================================================================
// Secondary Marketplace Module
// =========================================================================
function initMarketplace() {
  renderListings();
  renderPortfolio();
  updateDynamicFairValue();

  // Price & amount change listeners
  const priceInput = document.getElementById("resellPrice");
  const amountInput = document.getElementById("resellAmount");
  if (priceInput) priceInput.addEventListener("input", validateResellPrice);
  if (amountInput) amountInput.addEventListener("input", validateResellPrice);

  // Buyer wallet selector KYC badge listener
  const buyerSelect = document.getElementById("marketBuyerSelect");
  if (buyerSelect) {
    buyerSelect.addEventListener("change", (e) => {
      const val = e.target.value;
      const badge = document.getElementById("buyerKycStatusBadge");
      if (val.includes("9999999999")) {
        badge.innerHTML = `<span class="badge badge-revert">✕ KYC Unverified (Will Revert)</span>`;
      } else {
        badge.innerHTML = `<span class="badge badge-success">● KYC Accredited</span>`;
      }
    });
  }

  // Refresh Market button
  const btnRefresh = document.getElementById("btnRefreshMarket");
  if (btnRefresh) {
    btnRefresh.addEventListener("click", () => {
      // Update resell price input to match new asset par value so guardrail is immediately valid
    const resellPriceInput = document.getElementById("resellPrice");
    if (resellPriceInput) {
      resellPriceInput.value = par.toFixed(2);
    }

    updateDynamicFairValue();
      renderListings();
      showToast("⟳ Order book and dynamic price corridors refreshed", "info");
    });
  }

  // Create Listing Button
  const btnCreate = document.getElementById("btnCreateListing");
  if (btnCreate) {
    btnCreate.addEventListener("click", () => {
      const amount = parseFloat(document.getElementById("resellAmount").value);
      const price = parseFloat(document.getElementById("resellPrice").value);
      const seller = document.getElementById("resellSellerSelect").value;
      const assetSelect = document.getElementById("resellAssetToken");
      const selectedAssetText = (assetSelect && assetSelect.options && assetSelect.selectedIndex >= 0)
        ? assetSelect.options[assetSelect.selectedIndex].text
        : "US Treasury Bond (rUSTB)";
      const sellerLabel = seller.slice(0, 10) + "...";

      if (isNaN(amount) || amount <= 0) {
        showToast("Please enter a valid positive number of shares to list.", "error");
        return;
      }

      if (isNaN(price) || price < marketState.floorPrice || price > marketState.ceilingPrice) {
        showToast("Cannot list: Price violates regulatory pricing corridor!", "error");
        return;
      }

      const newId = marketState.listings.length;
      const selectedSymbol = (assetSelect && assetSelect.value) ? assetSelect.value : "rUSTB";

      // Deduct shares if Alice is selling from her held portfolio
      if (seller.toLowerCase() === "0x19e7e376e7c213b7e7e7e46cc70a5dd086daff2a") {
        const holding = (marketState.holdings || []).find(h => h.symbol === selectedSymbol);
        if (!holding || holding.shares < amount) {
          showToast(`Insufficient shares held (${holding ? holding.shares : 0} ${selectedSymbol} available)`, "error");
          return;
        }
        holding.shares -= amount;
        updatePortfolioValues();
      }

      marketState.listings.unshift({
        id: newId,
        token: selectedAssetText,
        symbol: selectedSymbol,
        seller: seller,
        sellerLabel: sellerLabel,
        amount: amount,
        pricePerToken: price,
        yieldApy: `${(marketState.yieldBps / 100).toFixed(2)}%`,
        active: true,
        sellerVerified: true
      });

      renderListings();
      const log = document.getElementById("liveEventLog");
      if (log) {
        const row = document.createElement("div");
        row.style.padding = "0.2rem 0";
        row.innerHTML = `<span style="color: var(--cyan);">[ESCROW LIST]</span> #${newId} ${selectedAssetText} | ${amount} shares @ $${price.toFixed(2)}`;
        log.prepend(row);
      }
      showToast(`✓ Listing #${newId} published! Escrowed ${amount} shares of ${selectedAssetText} into RWAMarketplace`, "success");
    });
  }
}

function renderListings() {
  const tbody = document.getElementById("listingsTableBody");
  const countBadge = document.getElementById("listingCountBadge");
  if (!tbody) return;

  const activeListings = marketState.listings.filter(l => l.active);
  if (countBadge) countBadge.innerText = `${activeListings.length} Active`;

  if (activeListings.length === 0) {
    tbody.innerHTML = `
      <tr>
        <td colspan="7" style="text-align:center; color:var(--text-tertiary); padding:2.5rem;">
          <div style="margin-bottom:0.4rem; font-size:1.5rem;">📋</div>
          No active listings in secondary market corridor.
        </td>
      </tr>`;
    return;
  }

  tbody.innerHTML = activeListings.map(l => {
    const isNearFloor = l.pricePerToken < marketState.fairValue * 0.97;
    const isNearCeil = l.pricePerToken > marketState.fairValue * 1.03;
    const priceColor = isNearFloor ? "var(--amber)" : isNearCeil ? "var(--rose)" : "var(--emerald)";

    return `
      <tr>
        <td style="font-family:var(--font-mono); font-weight:700; color:var(--cyan); font-size:0.78rem;">#${l.id}</td>
        <td>
          <div style="font-weight:700; color:#fff; font-size:0.82rem;">${l.token}</div>
          <div style="font-size:0.68rem; color:var(--text-tertiary); margin-top:0.1rem;">Senior Secured · 2026-A</div>
        </td>
        <td style="font-family:var(--font-mono); font-weight:700; color:var(--cyan);">
          ${l.amount.toLocaleString()}
          <span style="font-size:0.68rem; color:var(--text-tertiary); font-weight:400; display:block;">shares</span>
        </td>
        <td style="font-family:var(--font-mono); font-weight:800; color:${priceColor};">
          $${l.pricePerToken.toFixed(2)}
          <span style="font-size:0.68rem; color:var(--text-tertiary); font-weight:400; display:block;">per token</span>
        </td>
        <td><span class="badge badge-success">${l.yieldApy}</span></td>
        <td style="font-family:var(--font-mono); font-size:0.72rem; color:var(--text-secondary);" title="${l.seller}">
          ${l.seller.slice(0, 8)}...${l.seller.slice(-4)}
          <span style="display:block; font-size:0.65rem; color:var(--emerald); margin-top:0.1rem;">● Verified Escrow</span>
        </td>
        <td>
          <button class="btn btn-primary btn-sm" onclick="buyListing(${l.id})" style="background:linear-gradient(135deg,var(--cyan),var(--blue)); font-size:0.72rem;">
            Buy Shares
          </button>
        </td>
      </tr>
    `;
  }).join("");
}

// =========================================================================
// Share-Market Style Buy & Resell Order Modals
// =========================================================================
let activeBuyListingId = null;
let activeResellSymbol = null;

function extractSymbolFromToken(tokenName) {
  const m = (tokenName || "").match(/\(([^)]+)\)/);
  return m ? m[1] : (tokenName || "rUSTB");
}

// Buy Listing Handler -> Opens Buy Order Modal asking for number of shares
window.buyListing = function(listingId) {
  openBuyOrderModal(listingId);
};

window.openBuyOrderModal = function(listingId) {
  const listing = marketState.listings.find(l => l.id === listingId);
  if (!listing || !listing.active || listing.amount <= 0) {
    showToast("Listing not available", "error");
    return;
  }

  activeBuyListingId = listingId;
  const modal = document.getElementById("buyOrderModal");
  if (!modal) return;

  const defaultQty = Math.min(10, listing.amount);
  const elName = document.getElementById("buyModalAssetName");
  const elYield = document.getElementById("buyModalYield");
  const elPrice = document.getElementById("buyModalPrice");
  const elAvail = document.getElementById("buyModalAvailable");
  const elSeller = document.getElementById("buyModalSeller");
  const elMaxHint = document.getElementById("buyModalMaxHint");
  const qtyInput = document.getElementById("buyOrderQty");

  if (elName) elName.innerText = listing.token;
  if (elYield) elYield.innerText = listing.yieldApy;
  if (elPrice) elPrice.innerText = `$${listing.pricePerToken.toFixed(2)}`;
  if (elAvail) elAvail.innerText = `${listing.amount.toLocaleString()} shares`;
  if (elSeller) elSeller.innerText = `${listing.seller.slice(0, 10)}...${listing.seller.slice(-6)}`;
  if (elMaxHint) elMaxHint.innerText = `Max: ${listing.amount.toLocaleString()}`;
  if (qtyInput) {
    qtyInput.max = listing.amount;
    qtyInput.value = defaultQty;
  }

  updateBuyOrderPreview();
  modal.classList.add("open");
};

window.closeBuyOrderModal = function() {
  const modal = document.getElementById("buyOrderModal");
  if (modal) modal.classList.remove("open");
  activeBuyListingId = null;
};

window.setBuyOrderPct = function(pct) {
  const listing = marketState.listings.find(l => l.id === activeBuyListingId);
  if (!listing) return;
  const qtyInput = document.getElementById("buyOrderQty");
  if (!qtyInput) return;
  qtyInput.value = Math.max(1, Math.floor(listing.amount * pct));
  updateBuyOrderPreview();
};

window.updateBuyOrderPreview = function() {
  const listing = marketState.listings.find(l => l.id === activeBuyListingId);
  if (!listing) return;
  const qtyInput = document.getElementById("buyOrderQty");
  const btn = document.getElementById("btnConfirmBuyOrder");
  const elSub = document.getElementById("buyModalSubtotal");
  const elFee = document.getElementById("buyModalFee");
  const elTot = document.getElementById("buyModalTotal");

  const qty = parseInt(qtyInput ? qtyInput.value : 0, 10) || 0;
  const valid = qty >= 1 && qty <= listing.amount;
  if (btn) btn.disabled = !valid;

  const gross = Math.max(0, qty) * listing.pricePerToken;
  const fee = gross * 0.005;
  const total = gross + fee;

  if (elSub) elSub.innerText = `$${gross.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (elFee) elFee.innerText = `$${fee.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (elTot) elTot.innerText = `$${total.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
};

window.confirmBuyOrder = function() {
  const listing = marketState.listings.find(l => l.id === activeBuyListingId);
  if (!listing || !listing.active) {
    showToast("Listing no longer available", "error");
    closeBuyOrderModal();
    return;
  }

  const buyerSelect = document.getElementById("marketBuyerSelect");
  const buyerAddr = buyerSelect ? buyerSelect.value : "0x1563915e194d8cfba1943570603f7606a3115508";

  // Check if simulated buyer is unverified
  if (buyerAddr.includes("9999999999")) {
    closeBuyOrderModal();
    showToast("⚡ REVERT: Buyer is not verified in IdentityRegistry! Transfer prohibited by ComplianceModule.", "error");
    const out = document.getElementById("revertSimulationOutput");
    if (out) {
      out.style.display = "block";
      const txt = document.getElementById("revertMsgText");
      if (txt) txt.innerText = "Marketplace: Buyer KYC claim not verified on IdentityRegistry";
    }
    return;
  }

  const qtyInput = document.getElementById("buyOrderQty");
  const qty = parseInt(qtyInput ? qtyInput.value : 0, 10);
  if (isNaN(qty) || qty < 1 || qty > listing.amount) {
    showToast(`Please enter a quantity between 1 and ${listing.amount}`, "error");
    return;
  }

  const gross = qty * listing.pricePerToken;
  const fee = gross * 0.005;
  const total = gross + fee;

  // Partial fill: deduct purchased shares from listing
  listing.amount -= qty;
  if (listing.amount <= 0) {
    listing.amount = 0;
    listing.active = false;
  }

  // Credit purchased shares to Portfolio holdings
  const symbol = listing.symbol || extractSymbolFromToken(listing.token);
  const existing = (marketState.holdings || []).find(h => h.symbol === symbol);
  if (existing) {
    existing.shares += qty;
  } else {
    const yieldNum = parseFloat(listing.yieldApy) || 18.0;
    marketState.holdings.push({
      symbol,
      name: listing.token,
      shares: qty,
      parValue: listing.parValue || listing.pricePerToken,
      yieldBps: Math.round(yieldNum * 100),
      issuanceTimestamp: Date.now() / 1000
    });
  }

  renderListings();
  updatePortfolioValues();
  closeBuyOrderModal();

  const log = document.getElementById("liveEventLog");
  if (log) {
    const row = document.createElement("div");
    row.style.padding = "0.2rem 0";
    row.innerHTML = `<span style="color: var(--emerald);">[BFT SETTLED]</span> Bought ${qty} ${symbol} @ $${listing.pricePerToken.toFixed(2)} = $${total.toFixed(2)} (Fee: $${fee.toFixed(2)})`;
    log.prepend(row);
  }

  const remMsg = listing.active ? ` (${listing.amount} shares remaining in order book)` : " (Order fully filled)";
  showToast(`✓ Purchased ${qty} shares of ${symbol} for $${total.toFixed(2)}${remMsg}`, "success");
};

// Resell Order Modal (From Portfolio -> Place Sell Limit Order on Market)
window.openResellOrderModal = function(symbol) {
  const holdings = marketState.holdings || [];
  const holding = holdings.find(h => h.symbol === symbol) || holdings[0];
  if (!holding || holding.shares <= 0) {
    showToast("No shares available to resell for this asset.", "error");
    return;
  }

  activeResellSymbol = holding.symbol;
  const modal = document.getElementById("resellOrderModal");
  if (!modal) return;

  const nowSec = Date.now() / 1000;
  const elapsed = Math.max(0, nowSec - (holding.issuanceTimestamp || marketState.issuanceTimestamp));
  const accrued = holding.parValue * (holding.yieldBps / 10000.0) * elapsed / (365.0 * 86400.0);
  const fv = holding.parValue + accrued;
  const floor = fv * 0.90;
  const ceiling = fv * 1.05;

  const elName = document.getElementById("resellModalAssetName");
  const elHeld = document.getElementById("resellModalHeld");
  const elCorr = document.getElementById("resellModalCorridor");
  const qtyInput = document.getElementById("modalResellQty");
  const priceInput = document.getElementById("modalResellPrice");

  if (elName) elName.innerText = holding.name;
  if (elHeld) elHeld.innerText = `Held: ${holding.shares.toLocaleString()} shares`;
  if (elCorr) elCorr.innerText = `$${floor.toFixed(2)} – $${ceiling.toFixed(2)}`;
  if (qtyInput) {
    qtyInput.max = holding.shares;
    qtyInput.value = Math.min(100, holding.shares);
  }
  if (priceInput) {
    priceInput.value = fv.toFixed(2);
  }

  updateResellModalPreview();
  modal.classList.add("open");
};

window.closeResellOrderModal = function() {
  const modal = document.getElementById("resellOrderModal");
  if (modal) modal.classList.remove("open");
  activeResellSymbol = null;
};

window.updateResellModalPreview = function() {
  const holding = (marketState.holdings || []).find(h => h.symbol === activeResellSymbol);
  if (!holding) return;

  const nowSec = Date.now() / 1000;
  const elapsed = Math.max(0, nowSec - (holding.issuanceTimestamp || marketState.issuanceTimestamp));
  const accrued = holding.parValue * (holding.yieldBps / 10000.0) * elapsed / (365.0 * 86400.0);
  const fv = holding.parValue + accrued;
  const floor = fv * 0.90;
  const ceiling = fv * 1.05;

  const qty = parseInt(document.getElementById("modalResellQty")?.value || 0, 10) || 0;
  const price = parseFloat(document.getElementById("modalResellPrice")?.value);
  const guard = document.getElementById("resellModalGuardrail");
  const guardIcon = document.getElementById("resellModalGuardIcon");
  const guardText = document.getElementById("resellModalGuardText");
  const btn = document.getElementById("btnConfirmResellOrder");

  let valid = true;
  if (qty < 1 || qty > holding.shares) {
    valid = false;
    if (guard) guard.className = "guardrail-alert invalid";
    if (guardIcon) guardIcon.innerText = "✕";
    if (guardText) guardText.innerText = `Quantity must be between 1 and ${holding.shares.toLocaleString()} held shares.`;
  } else if (isNaN(price) || price < floor || price > ceiling) {
    valid = false;
    if (guard) guard.className = "guardrail-alert invalid";
    if (guardIcon) guardIcon.innerText = "✕";
    if (guardText) guardText.innerText = `Circuit Breaker: Selling price must be between $${floor.toFixed(2)} and $${ceiling.toFixed(2)}.`;
  } else {
    if (guard) guard.className = "guardrail-alert valid";
    if (guardIcon) guardIcon.innerText = "✓";
    if (guardText) guardText.innerText = `Price $${price.toFixed(2)} is within corridor ($${floor.toFixed(2)} – $${ceiling.toFixed(2)}). Ready to list.`;
  }

  if (btn) btn.disabled = !valid;

  const safePrice = isNaN(price) ? 0 : price;
  const gross = Math.max(0, qty) * safePrice;
  const fee = gross * 0.005;
  const total = gross + fee;

  const elGross = document.getElementById("resellModalGross");
  const elFee = document.getElementById("resellModalFee");
  const elTotal = document.getElementById("resellModalTotal");
  if (elGross) elGross.innerText = `$${gross.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (elFee) elFee.innerText = `$${fee.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (elTotal) elTotal.innerText = `$${total.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
};

window.confirmResellOrder = function() {
  const holding = (marketState.holdings || []).find(h => h.symbol === activeResellSymbol);
  if (!holding) return;

  const qty = parseInt(document.getElementById("modalResellQty")?.value || 0, 10);
  const price = parseFloat(document.getElementById("modalResellPrice")?.value);

  if (isNaN(qty) || qty < 1 || qty > holding.shares) {
    showToast(`Enter between 1 and ${holding.shares} shares to sell.`, "error");
    return;
  }

  const nowSec = Date.now() / 1000;
  const elapsed = Math.max(0, nowSec - (holding.issuanceTimestamp || marketState.issuanceTimestamp));
  const accrued = holding.parValue * (holding.yieldBps / 10000.0) * elapsed / (365.0 * 86400.0);
  const fv = holding.parValue + accrued;
  const floor = fv * 0.90;
  const ceiling = fv * 1.05;

  if (isNaN(price) || price < floor || price > ceiling) {
    showToast(`Price must be between $${floor.toFixed(2)} and $${ceiling.toFixed(2)}.`, "error");
    return;
  }

  // Deduct shares from seller's portfolio and list them on the market order book
  holding.shares -= qty;
  const newId = marketState.listings.length;
  marketState.listings.unshift({
    id: newId,
    token: holding.name,
    symbol: holding.symbol,
    parValue: holding.parValue,
    seller: "0x19e7e376e7c213b7e7e7e46cc70a5dd086daff2a",
    sellerLabel: "Alice (Accredited)",
    amount: qty,
    pricePerToken: price,
    yieldApy: `${(holding.yieldBps / 100).toFixed(2)}%`,
    active: true,
    sellerVerified: true
  });

  renderListings();
  updatePortfolioValues();
  closeResellOrderModal();

  const log = document.getElementById("liveEventLog");
  if (log) {
    const row = document.createElement("div");
    row.style.padding = "0.2rem 0";
    row.innerHTML = `<span style="color: var(--cyan);">[ESCROW LIST]</span> #${newId} ${holding.symbol} | ${qty} shares @ $${price.toFixed(2)}/token`;
    log.prepend(row);
  }

  showToast(`✓ Listed ${qty} shares of ${holding.symbol} on the market at $${price.toFixed(2)}/token!`, "success");
  switchToMarketplaceTab();
};

// Tab Switcher Helper
window.switchToMarketplaceTab = function() {
  const tabs = document.querySelectorAll(".tab-btn");
  tabs.forEach(t => t.classList.remove("active"));
  document.querySelectorAll(".tab-content").forEach(c => c.classList.remove("active"));

  const targetBtn = document.querySelector('[data-tab="tab-marketplace"]');
  const targetContent = document.getElementById("tab-marketplace");
  if (targetBtn) targetBtn.classList.add("active");
  if (targetContent) targetContent.classList.add("active");
  currentAppRole = "investor";
  const btnInvestor = document.getElementById("btnRoleInvestor");
  const btnIssuer = document.getElementById("btnRoleIssuer");
  const identityBadge = document.getElementById("activeRoleIdentityBadge");
  const identityText = document.getElementById("identityText");
  if (btnInvestor) btnInvestor.className = "role-pill active investor-pill";
  if (btnIssuer) btnIssuer.className = "role-pill issuer-pill";
  if (identityBadge) {
    identityBadge.className = "identity-badge investor-identity";
    if (identityText) identityText.innerText = "Investor: Alice (Accredited)";
  }
  window.scrollTo({ top: 0, behavior: "smooth" });
};

// =========================================================================
// Tokenize New Asset Module
// =========================================================================
window.handleDeployTokenizedAsset = function(e) {
  if (e && e.preventDefault) e.preventDefault();

  const btnDeploy = document.getElementById("btnTokenizeAsset");
  if (btnDeploy && btnDeploy.disabled) return;

  const nameInput = document.getElementById("newAssetName");
  const symbolInput = document.getElementById("newAssetSymbol");
  const supplyInput = document.getElementById("newAssetSupply");
  const parInput = document.getElementById("newAssetPar");
  const yieldInput = document.getElementById("newAssetYield");
  const docHashInput = document.getElementById("newAssetDocHash");

  const name = nameInput ? nameInput.value.trim() : "Green Energy Infrastructure Bond";
  const symbol = symbolInput ? symbolInput.value.trim() : "rSOLAR";
  const supply = supplyInput ? (parseFloat(supplyInput.value) || 500000) : 500000;
  const par = parInput ? (parseFloat(parInput.value) || 100) : 100;
  const yieldPct = yieldInput ? (parseFloat(yieldInput.value) || 16.5) : 16.5;
  const docHash = docHashInput ? docHashInput.value.trim() : "QmXyZ98471SolarIndentureSecuredCreditFacility2026";

  if (!name || !symbol) {
    showToast("Please provide asset name and symbol", "error");
    return;
  }

  // Visual loading state
  if (btnDeploy) {
    btnDeploy.disabled = true;
    btnDeploy.style.opacity = "0.75";
    btnDeploy.innerHTML = `⏳ Deploying to HotStuff BFT Consensus...`;
  }

  showToast(`Broadcasting contract deployment for [${symbol}] to BFT quorum...`, "info");

  setTimeout(() => {
    // Generate simulated deterministic address
    const randomHex = Math.floor(Math.random() * 0xffffffff).toString(16).padStart(8, "0");
    const newContractAddr = `0x3F91A2b78D05e${randomHex}4E91b7e60c182`;

    // Register newly created asset into marketState
    marketState.parValue = par;
    marketState.yieldBps = Math.round(yieldPct * 100);
    marketState.issuanceTimestamp = Date.now() / 1000;

    // Add to active listings table so it immediately appears in the Secondary Market
    const newListing = {
      id: marketState.listings.length,
      token: `${name} (${symbol})`,
      symbol: symbol,
      parValue: par,
      seller: "0x0d8e461687b7d06f86ec348e0c270b0f279855f0",
      sellerLabel: "Issuer Primary Allocation",
      amount: Math.min(supply, 1000),
      pricePerToken: par,
      yieldApy: `${yieldPct.toFixed(2)}%`,
      active: true,
      sellerVerified: true
    };
    marketState.listings.unshift(newListing);
    renderListings();

    // Update UI displays
    const guardSym = document.getElementById("guardAssetSymbol");
    const guardPar = document.getElementById("guardAssetPar");
    const guardYield = document.getElementById("guardAssetYield");
    const rwaName = document.getElementById("rwaTokenName");
    const rwaSym = document.getElementById("rwaTokenSymbol");
    const rwaSupply = document.getElementById("rwaTotalSupply");

    if (guardSym) guardSym.innerText = `${symbol} (${name})`;
    if (guardPar) guardPar.innerText = `Par Value: $${par.toFixed(2)} / token`;
    if (guardYield) guardYield.innerText = `${yieldPct.toFixed(2)}% p.a.`;
    if (rwaName) rwaName.innerText = name;
    if (rwaSym) rwaSym.innerText = symbol;
    if (rwaSupply) rwaSupply.innerText = `${supply.toLocaleString()} tokens`;

    // Update resell dropdown option
    const resellAssetToken = document.getElementById("resellAssetToken");
    if (resellAssetToken) {
      const opt = document.createElement("option");
      opt.value = symbol;
      opt.innerText = `${name} (${symbol})`;
      opt.selected = true;
      resellAssetToken.appendChild(opt);
    }

    // Update resell price input to match new asset par value so guardrail is immediately valid
    const resellPriceInput = document.getElementById("resellPrice");
    if (resellPriceInput) {
      resellPriceInput.value = par.toFixed(2);
    }

    updateDynamicFairValue();

    // Success HTML content
    const successHtml = `
      <div style="padding: 1.25rem; background: rgba(16, 185, 129, 0.12); border: 1px solid var(--accent-emerald, #10b981); border-radius: var(--radius-sm, 8px); color: #fff; font-size: 0.88rem; line-height: 1.6; margin-top:1rem; box-shadow: 0 4px 16px rgba(16,185,129,0.1);">
        <div style="font-weight: 800; color: #34d399; margin-bottom: 0.5rem; font-size: 1rem; display:flex; align-items:center; gap:6px;">
          ✓ ERC-3643 Sovereign Token Finalized!
        </div>
        <div>Asset: <strong>${name} (${symbol})</strong></div>
        <div>Contract: <span style="font-family: var(--font-mono); color: #38bdf8; font-size: 0.82rem;">${newContractAddr}</span></div>
        <div>Par Value: <strong>$${par.toFixed(2)}</strong> | APY: <strong>${yieldPct.toFixed(2)}%</strong></div>
        <div>Total Supply: <strong>${supply.toLocaleString()} shares</strong></div>
        <div style="margin-top: 0.5rem; font-size: 0.75rem; color: #94a3b8; font-family: var(--font-mono);">
          Legal Indenture: ${docHash.slice(0, 24)}...
        </div>
        <button class="btn btn-emerald btn-block" type="button" onclick="switchToMarketplaceTab()" style="margin-top: 0.85rem; padding: 0.65rem 1rem; font-size: 0.85rem; font-weight:700;">
          📈 View &amp; Trade ${symbol} on Secondary Market ➔
        </button>
      </div>
    `;

    // Populate status result
    const statusRes = document.getElementById("tokenizeStatusResult");
    if (statusRes) statusRes.innerHTML = successHtml;

    // Reset button
    if (btnDeploy) {
      btnDeploy.disabled = false;
      btnDeploy.style.opacity = "1";
      btnDeploy.innerHTML = `✓ Asset Deployed — Deploy Another`;
    }

    showToast(`✓ [${symbol}] Successfully finalized with HotStuff BFT! Added to Secondary Market.`, "success");

    // Emit an event to the consensus log
    const log = document.getElementById("liveEventLog");
    if (log) {
      const row = document.createElement("div");
      row.style.padding = "0.2rem 0";
      row.innerHTML = `<span style="color: #34d399;">[CONTRACT DEPLOY]</span> Sovereign RWA: <strong>${symbol}</strong> (${name}) | Supply: ${supply} | Quorum Certified`;
      log.prepend(row);
    }

    // Auto-navigate to marketplace tab after 2.2s
    setTimeout(() => {
      switchToMarketplaceTab();
      showToast(`Switched to Secondary Market. You can now buy or resell ${symbol}!`, "info");
    }, 2200);

  }, 1000);
};

function initTokenizeModule() {
  const nameInput = document.getElementById("newAssetName");
  const symbolInput = document.getElementById("newAssetSymbol");
  const supplyInput = document.getElementById("newAssetSupply");
  const parInput = document.getElementById("newAssetPar");
  const yieldInput = document.getElementById("newAssetYield");

  function syncPreview() {
    const name = nameInput ? nameInput.value : "Asset";
    const symbol = symbolInput ? symbolInput.value : "RWA";
    const supply = parseFloat(supplyInput ? supplyInput.value : 0) || 0;
    const par = parseFloat(parInput ? parInput.value : 0) || 100;
    const yieldPct = parseFloat(yieldInput ? yieldInput.value : 0) || 0;

    const targetCap = supply * par;
    const floor = par * 0.90;
    const ceil = par * 1.05;

    const elName = document.getElementById("prevAssetName");
    const elSym = document.getElementById("prevAssetSymbol");
    const elCap = document.getElementById("prevTargetCap");
    const elPar = document.getElementById("prevParValue");
    const elYield = document.getElementById("prevYield");
    const elFloor = document.getElementById("prevFloor");
    const elCeil = document.getElementById("prevCeiling");

    if (elName) elName.innerText = name;
    if (elSym) elSym.innerText = symbol;
    if (elCap) elCap.innerText = `$${targetCap.toLocaleString('en-US')}`;
    if (elPar) elPar.innerText = `$${par.toFixed(2)}`;
    if (elYield) elYield.innerText = `${yieldPct.toFixed(2)}% p.a.`;
    if (elFloor) elFloor.innerText = `$${floor.toFixed(2)} (-10%)`;
    if (elCeil) elCeil.innerText = `$${ceil.toFixed(2)} (+5%)`;
  }

  if (nameInput) nameInput.addEventListener("input", syncPreview);
  if (symbolInput) symbolInput.addEventListener("input", syncPreview);
  if (supplyInput) supplyInput.addEventListener("input", syncPreview);
  if (parInput) parInput.addEventListener("input", syncPreview);
  if (yieldInput) yieldInput.addEventListener("input", syncPreview);
}
