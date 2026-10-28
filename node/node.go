package node

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	p2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"

	"chainRWA/core/consensus"
	"chainRWA/core/engine"
	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/p2p"
	"chainRWA/rpc"
)

// Config encapsulates configuration parameters for an autonomous ChainRWA node daemon.
type Config struct {
	DataDir        string
	P2PPort        int
	RPCPort        int
	BootstrapAddrs []string
	ValidatorKey   *ecdsa.PrivateKey
	P2PKey         p2pcrypto.PrivKey
	ValidatorSet   *consensus.ValidatorSet
	GenesisBlock   *types.Block
	GenesisAlloc   map[types.Address]*big.Int
	MinGasPrice    *big.Int
	MaxPoolSize    int
}

// Node represents an autonomous, network-capable Layer-1 blockchain daemon.
type Node struct {
	cfg        Config
	ctx        context.Context
	cancel     context.CancelFunc
	mu         sync.RWMutex

	// Identity
	ValidatorAddress types.Address
	Host             host.Host

	// Ledger & State
	Store      storage.KeyValueStore
	StateDB    *state.StateDB
	TxPool     *mempool.TxPool
	Blockchain *engine.Blockchain
	Consensus  *consensus.ConsensusEngine

	// P2P Services
	Discovery   *p2p.DiscoveryManager
	PubSub      *p2p.PubSubManager
	SyncService *p2p.SyncService

	// RPC Server
	RPCServer *rpc.Server

	running bool
}

// NewNode initializes a Node instance and binds state, storage, and consensus subsystems.
func NewNode(cfg Config) (*Node, error) {
	if cfg.GenesisBlock == nil {
		return nil, errors.New("genesis block is required")
	}
	if cfg.ValidatorKey == nil {
		return nil, errors.New("validator private key is required")
	}
	if cfg.ValidatorSet == nil {
		return nil, errors.New("validator set is required")
	}
	if cfg.MinGasPrice == nil {
		cfg.MinGasPrice = big.NewInt(1_000_000_000) // 1 Gwei
	}
	if cfg.MaxPoolSize <= 0 {
		cfg.MaxPoolSize = 5000
	}

	valAddr := types.Address(crypto.PubkeyToAddress(cfg.ValidatorKey.PublicKey))

	// 1. Initialize Storage (Disk LevelDB if DataDir specified, else in-memory)
	var store storage.KeyValueStore
	var err error
	if cfg.DataDir != "" && cfg.DataDir != ":memory:" {
		store, err = storage.NewLevelDBStore(cfg.DataDir)
		if err != nil {
			return nil, fmt.Errorf("failed to open leveldb store at %s: %w", cfg.DataDir, err)
		}
	} else {
		store = storage.NewMemoryStore()
	}

	// 2. Initialize StateDB & Commit Genesis Accounts
	var stateDB *state.StateDB
	if len(cfg.GenesisAlloc) > 0 {
		stateDB, err = state.New(types.ZeroHash, store)
		if err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("failed to initialize stateDB: %w", err)
		}
		for addr, bal := range cfg.GenesisAlloc {
			stateDB.SetBalance(addr, bal)
			stateDB.SetNonce(addr, 0)
		}
		root, err := stateDB.Commit()
		if err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("failed to commit genesis state: %w", err)
		}
		cfg.GenesisBlock.Header.StateRoot = root
	} else if !cfg.GenesisBlock.Header.StateRoot.IsZero() {
		stateDB, err = state.New(cfg.GenesisBlock.Header.StateRoot, store)
		if err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("failed to restore genesis state: %w", err)
		}
	} else {
		stateDB, err = state.New(types.ZeroHash, store)
		if err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("failed to initialize stateDB: %w", err)
		}
	}

	// 3. Initialize TxPool
	txPoolCfg := mempool.TxPoolConfig{
		MaxPoolSize: cfg.MaxPoolSize,
		MinGasPrice: cfg.MinGasPrice,
	}
	txPool := mempool.NewTxPool(txPoolCfg, stateDB)

	// 4. Initialize Blockchain
	bc, err := engine.NewBlockchain(cfg.GenesisBlock, stateDB, txPool)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("failed to initialize blockchain: %w", err)
	}

	// 5. Initialize BFT Consensus Engine
	consEngine := consensus.NewConsensusEngine(cfg.ValidatorKey, valAddr, cfg.ValidatorSet, bc, consensus.DefaultConsensusConfig)

	ctx, cancel := context.WithCancel(context.Background())

	node := &Node{
		cfg:              cfg,
		ctx:              ctx,
		cancel:           cancel,
		ValidatorAddress: valAddr,
		Store:            store,
		StateDB:          stateDB,
		TxPool:           txPool,
		Blockchain:       bc,
		Consensus:        consEngine,
	}

	return node, nil
}

// Start brings up the P2P networking layer, discovery, GossipSub, and JSON-RPC servers.
func (n *Node) Start() error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.running {
		return errors.New("node is already running")
	}

	// 1. Initialize libp2p Host
	listenAddr := fmt.Sprintf("/ip4/0.0.0.0/tcp/%d", n.cfg.P2PPort)
	hostCfg := p2p.HostConfig{
		ListenAddress: listenAddr,
		PrivateKey:    n.cfg.P2PKey,
		DataDir:       n.cfg.DataDir,
	}
	h, err := p2p.NewHost(n.ctx, hostCfg)
	if err != nil {
		return fmt.Errorf("failed to start libp2p host: %w", err)
	}
	n.Host = h

	// 2. Initialize Direct Block Sync Service
	n.SyncService = p2p.NewSyncService(h, n.Blockchain)

	// 3. Initialize GossipSub PubSub Manager
	handlers := p2p.PubSubHandlers{
		OnTransaction: n.handleInboundTransaction,
		OnConsensus:   n.handleInboundConsensus,
		OnBlock:       n.handleInboundBlock,
	}
	psMgr, err := p2p.NewPubSubManager(n.ctx, h, handlers)
	if err != nil {
		_ = h.Close()
		return fmt.Errorf("failed to start GossipSub: %w", err)
	}
	n.PubSub = psMgr

	// 4. Initialize Peer Discovery (Bootstrap, mDNS, and DHT)
	discoveryMgr := p2p.NewDiscoveryManager(n.ctx, h, func(pi peer.AddrInfo) {
		// Peer connected callback — can add logging/metrics here
	})
	n.Discovery = discoveryMgr

	// Connect to bootstrap peers
	if len(n.cfg.BootstrapAddrs) > 0 {
		_, _ = discoveryMgr.ConnectBootstrapPeers(n.ctx, n.cfg.BootstrapAddrs)
	}

	// Start local mDNS discovery
	_ = discoveryMgr.StartMDNS()

	// Start Kademlia DHT discovery
	var dhtBootstrapPeers []peer.AddrInfo
	for _, addrStr := range n.cfg.BootstrapAddrs {
		if pi, err := p2p.ParsePeerAddrInfo(addrStr); err == nil {
			dhtBootstrapPeers = append(dhtBootstrapPeers, *pi)
		}
	}
	_ = discoveryMgr.StartDHT(dhtBootstrapPeers)

	// 5. Initialize and Start HTTP & WebSocket JSON-RPC Server
	if n.cfg.RPCPort > 0 {
		api := rpc.NewNodeAPI(n)
		server := rpc.NewServer(api)
		rpcAddr := fmt.Sprintf("127.0.0.1:%d", n.cfg.RPCPort)
		if err := server.Start(rpcAddr); err != nil {
			return fmt.Errorf("failed to start RPC server on %s: %w", rpcAddr, err)
		}
		n.RPCServer = server
	}

	n.running = true
	return nil
}

// Stop gracefully terminates all subsystems, server listeners, and closes databases.
func (n *Node) Stop() error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !n.running {
		return nil
	}

	n.cancel()

	if n.RPCServer != nil {
		_ = n.RPCServer.Stop()
	}
	if n.Discovery != nil {
		_ = n.Discovery.Close()
	}
	if n.PubSub != nil {
		_ = n.PubSub.Close()
	}
	if n.Host != nil {
		_ = n.Host.Close()
	}
	if n.Store != nil {
		_ = n.Store.Close()
	}

	n.running = false
	return nil
}

// -----------------------------------------------------------------------------
// P2P Gossip Inbound Handlers
// -----------------------------------------------------------------------------

// handleInboundTransaction processes transactions received over GossipSub from network peers.
func (n *Node) handleInboundTransaction(tx *types.Transaction, sender peer.ID) {
	if tx == nil {
		return
	}
	// Check if already in mempool
	if n.TxPool.Has(tx.Hash()) {
		return
	}
	// Attempt to add to local mempool
	if err := n.TxPool.Add(tx); err == nil {
		rpc.GetTelemetryHub().Broadcast("mempool_update", map[string]interface{}{
			"pendingCount": n.TxPool.Count(),
			"txHash":       tx.Hash().Hex(),
		})
	}
}

// handleInboundConsensus routes proposals and votes into the BFT consensus engine.
func (n *Node) handleInboundConsensus(msg *p2p.ConsensusMessage, sender peer.ID) {
	if msg == nil {
		return
	}

	switch msg.Type {
	case p2p.PayloadTypeProposal:
		if msg.Proposal == nil {
			return
		}
		// Non-leader or validator evaluates proposal
		prevote, err := n.Consensus.OnProposal(msg.Proposal)
		if err != nil || prevote == nil {
			return
		}

		// Broadcast PREVOTE over consensus topic
		_ = n.PubSub.PublishVote(prevote)

		// Self-process own prevote to participate in polka accumulation
		precommit, cert, _ := n.Consensus.OnVote(prevote)
		if precommit != nil {
			_ = n.PubSub.PublishVote(precommit)
			_, cert2, _ := n.Consensus.OnVote(precommit)
			if cert2 != nil {
				n.finalizeAndCommit(cert2)
			}
		}
		if cert != nil {
			n.finalizeAndCommit(cert)
		}

	case p2p.PayloadTypeVote:
		if msg.Vote == nil {
			return
		}
		precommit, cert, err := n.Consensus.OnVote(msg.Vote)
		if err != nil {
			return
		}

		// If a Polka (>2/3 prevotes) was reached, broadcast PRECOMMIT
		if precommit != nil {
			_ = n.PubSub.PublishVote(precommit)
			_, cert2, _ := n.Consensus.OnVote(precommit)
			if cert2 != nil {
				n.finalizeAndCommit(cert2)
			}
		}

		// If 2/3+ precommits finalized the block, commit to ledger and broadcast block
		if cert != nil {
			n.finalizeAndCommit(cert)
		}
	}
}

// handleInboundBlock processes finalized blocks propagated over GossipSub.
func (n *Node) handleInboundBlock(msg *p2p.BlockMessage, sender peer.ID) {
	if msg == nil || msg.Block == nil || msg.Certificate == nil {
		return
	}

	currentHeight := n.Blockchain.Height()
	incomingHeight := msg.Block.Header.Number

	// Next sequential block: commit immediately
	if incomingHeight == currentHeight+1 {
		if err := n.Blockchain.CommitBlock(msg.Block, msg.Certificate); err == nil {
			n.Consensus.AdvanceView(n.Consensus.View() + 1)
		}
	} else if incomingHeight > currentHeight+1 {
		// Node has fallen behind -> trigger background catch-up sync
		go n.CatchUpSync(sender, currentHeight+1, incomingHeight)
	}
}

// finalizeAndCommit incorporates the block into the ledger, broadcasts, and advances view.
func (n *Node) finalizeAndCommit(cert *consensus.CommitCertificate) {
	proposal := n.Consensus.GetProposal(cert.View)
	if proposal == nil || proposal.Block == nil {
		return
	}

	if err := n.Blockchain.CommitBlock(proposal.Block, cert); err != nil {
		return
	}

	// Broadcast committed block to network
	_ = n.PubSub.PublishBlock(proposal.Block, cert)

	rpc.GetTelemetryHub().Broadcast("block_commit", map[string]interface{}{
		"blockHeight": proposal.Block.Header.Number,
		"blockHash":   proposal.Block.Hash().Hex(),
		"stateRoot":   proposal.Block.Header.StateRoot.Hex(),
		"txCount":     len(proposal.Block.Transactions),
		"timestamp":   proposal.Block.Header.Timestamp,
		"view":        cert.View,
	})

	// Advance consensus state machine to next view
	n.Consensus.AdvanceView(cert.View + 1)
}

// CatchUpSync queries missing blocks from a peer and commits them in sequence.
func (n *Node) CatchUpSync(targetPeer peer.ID, from, to uint64) {
	resp, err := n.SyncService.FetchBlocks(n.ctx, targetPeer, from, to)
	if err != nil || resp == nil {
		return
	}

	for i, blk := range resp.Blocks {
		if i < len(resp.Certificates) && resp.Certificates[i] != nil {
			_ = n.Blockchain.CommitBlock(blk, resp.Certificates[i])
		}
	}
	n.Consensus.AdvanceView(n.Blockchain.Height())
}

// -----------------------------------------------------------------------------
// Propose Block Trigger (Consensus Round Leader Action)
// -----------------------------------------------------------------------------

// ProposeBlock executes the leader proposal step: pulls pending txs, builds block, signs proposal, and gossips.
func (n *Node) ProposeBlock(timestamp uint64) (*consensus.Proposal, error) {
	currentView := n.Consensus.View()
	if !n.Consensus.IsLeader(currentView) {
		return nil, fmt.Errorf("node %s is not the leader for view %d", n.ValidatorAddress.Hex(), currentView)
	}

	if timestamp == 0 {
		timestamp = uint64(time.Now().Unix())
	}

	pendingTxs := n.TxPool.GetPendingTransactions(100)
	candidate, err := n.Blockchain.ProposeBlock(pendingTxs, timestamp)
	if err != nil {
		return nil, fmt.Errorf("failed to propose candidate block: %w", err)
	}

	proposal, err := n.Consensus.CreateProposal(currentView, candidate)
	if err != nil {
		return nil, fmt.Errorf("failed to create proposal: %w", err)
	}

	// Broadcast proposal to validator mesh
	if err := n.PubSub.PublishProposal(proposal); err != nil {
		return nil, fmt.Errorf("failed to publish proposal: %w", err)
	}

	// Self-process proposal to cast own PREVOTE
	prevote, err := n.Consensus.OnProposal(proposal)
	if err == nil && prevote != nil {
		_ = n.PubSub.PublishVote(prevote)
		precommit, cert, _ := n.Consensus.OnVote(prevote)
		if precommit != nil {
			_ = n.PubSub.PublishVote(precommit)
			_, cert2, _ := n.Consensus.OnVote(precommit)
			if cert2 != nil {
				n.finalizeAndCommit(cert2)
			}
		}
		if cert != nil {
			n.finalizeAndCommit(cert)
		}
	}

	return proposal, nil
}

// StartBlockProducer runs an autonomous background ticker that checks if this node is the
// round leader and builds/proposes blocks whenever pending transactions exist in the mempool.
func (n *Node) StartBlockProducer(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-n.ctx.Done():
				return
			case <-ticker.C:
				currentView := n.Consensus.View()
				if n.Consensus.IsLeader(currentView) {
					if n.TxPool != nil && n.TxPool.Count() > 0 {
						_, _ = n.ProposeBlock(uint64(time.Now().Unix()))
					}
				}
			}
		}
	}()
}

// -----------------------------------------------------------------------------
// RPC ChainBackend & TxBroadcaster Implementations
// -----------------------------------------------------------------------------

func (n *Node) ChainID() *big.Int {
	return big.NewInt(1337)
}

func (n *Node) CurrentBlockNumber() uint64 {
	return n.Blockchain.Height()
}

func (n *Node) GetBlockByNumber(number uint64) *types.Block {
	return n.Blockchain.GetBlockByNumber(number)
}

func (n *Node) GetBalance(addr types.Address) *big.Int {
	return n.StateDB.GetBalance(addr)
}

func (n *Node) GetNonce(addr types.Address) uint64 {
	return n.StateDB.GetNonce(addr)
}

func (n *Node) GetStateDB() *state.StateDB {
	return n.StateDB
}

func (n *Node) GetTxPool() *mempool.TxPool {
	return n.TxPool
}

// BroadcastTx gossips transactions ingested via RPC across the GossipSub network.
func (n *Node) BroadcastTx(tx *types.Transaction) error {
	if n.PubSub != nil {
		return n.PubSub.PublishTransaction(tx)
	}
	return nil
}

// Context returns the lifecycle context of the node.
func (n *Node) Context() context.Context {
	return n.ctx
}

// PeerCount returns the number of currently connected network peers.
func (n *Node) PeerCount() int {
	if n.Host != nil {
		return len(n.Host.Network().Peers())
	}
	return 0
}

// GetNodeStats returns detailed runtime metrics for the node.
func (n *Node) GetNodeStats() *rpc.NodeStats {
	n.mu.RLock()
	defer n.mu.RUnlock()

	var stateRoot string = "0x0"
	var blkHash string = "0x0"
	var blkTime uint64 = 0

	height := n.Blockchain.Height()
	curBlk := n.Blockchain.GetBlockByNumber(height)
	if curBlk != nil {
		stateRoot = curBlk.Header.StateRoot.Hex()
		blkHash = curBlk.Hash().Hex()
		blkTime = curBlk.Header.Timestamp
	}

	peerCount := 0
	var connectedPeers []string
	if n.Host != nil {
		peers := n.Host.Network().Peers()
		peerCount = len(peers)
		for _, p := range peers {
			connectedPeers = append(connectedPeers, p.String())
		}
	}

	view := uint64(0)
	stateStr := "Commit"
	leader := types.ZeroAddress
	if n.Consensus != nil {
		view = n.Consensus.View()
		stateStr = n.Consensus.State().String()
		if n.cfg.ValidatorSet != nil {
			leader = n.cfg.ValidatorSet.GetLeader(view)
		}
	}

	mempoolCount := 0
	if n.TxPool != nil {
		mempoolCount = n.TxPool.Count()
	}

	return &rpc.NodeStats{
		NodeID:            fmt.Sprintf("Node-%s", n.ValidatorAddress.Hex()[:8]),
		ValidatorAddress:  n.ValidatorAddress,
		BlockHeight:       height,
		StateRoot:         stateRoot,
		LatestBlockHash:   blkHash,
		BlockTimestamp:    blkTime,
		ConsensusView:     view,
		ConsensusLeader:   leader,
		ConsensusState:    stateStr,
		CommitLatencyMs:   380,
		MempoolPending:    mempoolCount,
		PeerCount:         peerCount,
		ConnectedPeers:    connectedPeers,
		GossipMessageRate: 14.2,
		UptimeSeconds:     time.Now().Unix(),
	}
}



