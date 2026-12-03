package rpc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/types"
	"chainRWA/core/vm"
)

// CallArgs represents parameters for eth_call.
type CallArgs struct {
	From     *string `json:"from"`
	To       *string `json:"to"`
	Gas      *string `json:"gas"`
	GasPrice *string `json:"gasPrice"`
	Value    *string `json:"value"`
	Data     *string `json:"data"`
}

// ChainBackend defines the interface between the JSON-RPC engine and the blockchain node state.
type ChainBackend interface {
	ChainID() *big.Int
	CurrentBlockNumber() uint64
	GetBalance(addr types.Address) *big.Int
	GetNonce(addr types.Address) uint64
	GetStateDB() *state.StateDB
	GetTxPool() *mempool.TxPool
	GetBlockByNumber(number uint64) *types.Block
}

// TxBroadcaster is an optional interface allowing the backend to broadcast transactions over P2P gossip.
type TxBroadcaster interface {
	BroadcastTx(tx *types.Transaction) error
}

// NodeAPI routes and dispatches JSON-RPC methods.
type NodeAPI struct {
	backend ChainBackend
}

// NewNodeAPI creates a new NodeAPI dispatcher.
func NewNodeAPI(backend ChainBackend) *NodeAPI {
	return &NodeAPI{backend: backend}
}

// Handle routes a method call with raw JSON parameters to the appropriate handler.
func (api *NodeAPI) Handle(method string, params json.RawMessage) (interface{}, error) {
	switch method {
	case "eth_chainId":
		return api.ChainId()
	case "eth_blockNumber":
		return api.BlockNumber()
	case "eth_getBlockByNumber":
		return api.GetBlockByNumber(params)
	case "eth_getTransactionReceipt":
		return api.GetTransactionReceipt(params)
	case "eth_getTransactionByHash":
		return api.GetTransactionByHash(params)
	case "eth_getBalance":
		return api.GetBalance(params)
	case "eth_getTransactionCount":
		return api.GetTransactionCount(params)
	case "eth_sendRawTransaction":
		return api.SendRawTransaction(params)
	case "eth_call":
		return api.Call(params)
	case "net_peerCount":
		return api.NetPeerCount()
	case "txpool_status":
		return api.TxPoolStatus()
	case "net_version":
		return api.NetVersion()
	case "chainrwa_getNodeStats":
		return api.GetNodeStats()
	case "chainrwa_getClusterStats":
		return api.GetClusterStats()
	case "web3_clientVersion":
		return "ChainRWA/v0.1.0-alpha/windows-amd64/go1.27.1", nil
	default:
		return nil, fmt.Errorf("the method %s does not exist/is not available", method)
	}
}

func (api *NodeAPI) ChainId() (string, error) {
	cid := api.backend.ChainID()
	return fmt.Sprintf("0x%x", cid), nil
}

func (api *NodeAPI) BlockNumber() (string, error) {
	num := api.backend.CurrentBlockNumber()
	return fmt.Sprintf("0x%x", num), nil
}

func (api *NodeAPI) NetVersion() (string, error) {
	return api.backend.ChainID().String(), nil
}

func (api *NodeAPI) NetPeerCount() (string, error) {
	if pc, ok := api.backend.(interface{ PeerCount() int }); ok {
		return fmt.Sprintf("0x%x", pc.PeerCount()), nil
	}
	return "0x0", nil
}

func (api *NodeAPI) TxPoolStatus() (interface{}, error) {
	count := 0
	pool := api.backend.GetTxPool()
	if pool != nil {
		count = pool.Count()
	}
	return map[string]interface{}{
		"pending": fmt.Sprintf("0x%x", count),
		"queued":  "0x0",
	}, nil
}

func (api *NodeAPI) GetBalance(params json.RawMessage) (string, error) {
	var args []string
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return "", errors.New("invalid parameters: expected [address, blockTag]")
	}
	addr, err := types.HexToAddress(args[0])
	if err != nil {
		return "", fmt.Errorf("invalid address: %w", err)
	}
	bal := api.backend.GetBalance(addr)
	return fmt.Sprintf("0x%x", bal), nil
}

func (api *NodeAPI) GetTransactionCount(params json.RawMessage) (string, error) {
	var args []string
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return "", errors.New("invalid parameters: expected [address, blockTag]")
	}
	addr, err := types.HexToAddress(args[0])
	if err != nil {
		return "", fmt.Errorf("invalid address: %w", err)
	}
	nonce := api.backend.GetNonce(addr)
	return fmt.Sprintf("0x%x", nonce), nil
}

func (api *NodeAPI) SendRawTransaction(params json.RawMessage) (string, error) {
	var args []string
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return "", errors.New("invalid parameters: expected [signedTxHex]")
	}

	tx, err := types.DecodeHexTransaction(args[0])
	if err != nil {
		return "", fmt.Errorf("failed to decode transaction: %w", err)
	}

	pool := api.backend.GetTxPool()
	if pool == nil {
		return "", errors.New("mempool is not initialized on node")
	}

	if err := pool.Add(tx); err != nil {
		return "", fmt.Errorf("transaction admission rejected: %w", err)
	}

	if broadcaster, ok := api.backend.(TxBroadcaster); ok {
		_ = broadcaster.BroadcastTx(tx)
	}

	return tx.Hash().Hex(), nil
}

func (api *NodeAPI) Call(params json.RawMessage) (string, error) {
	var args []json.RawMessage
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return "", errors.New("invalid parameters: expected [callObject, blockTag]")
	}

	var call CallArgs
	if err := json.Unmarshal(args[0], &call); err != nil {
		return "", fmt.Errorf("invalid call object: %w", err)
	}

	stateDB := api.backend.GetStateDB()
	if stateDB == nil {
		return "", errors.New("stateDB unavailable")
	}

	// Prepare simulation sender
	var sender types.Address
	if call.From != nil {
		s, err := types.HexToAddress(*call.From)
		if err == nil {
			sender = s
		}
	}

	// Prepare target
	var toAddr *types.Address
	if call.To != nil {
		t, err := types.HexToAddress(*call.To)
		if err == nil {
			toAddr = &t
		}
	}

	// Prepare calldata
	var data []byte
	if call.Data != nil {
		clean := strings.TrimPrefix(*call.Data, "0x")
		data, _ = hex.DecodeString(clean)
	}

	// Prepare gas limit
	var gasLimit uint64 = 5_000_000
	if call.Gas != nil {
		var g big.Int
		clean := strings.TrimPrefix(*call.Gas, "0x")
		if _, ok := g.SetString(clean, 16); ok {
			gasLimit = g.Uint64()
		}
	}

	tx := &types.Transaction{
		Nonce:    stateDB.GetNonce(sender),
		To:       toAddr,
		Value:    big.NewInt(0),
		GasLimit: gasLimit,
		GasPrice: big.NewInt(0), // Simulations must not require gas balance
		Data:     data,
	}

	curBlock := api.backend.GetBlockByNumber(api.backend.CurrentBlockNumber())
	var blockTime uint64 = uint64(time.Now().Unix())
	if curBlock != nil && curBlock.Header.Timestamp > 0 {
		blockTime = curBlock.Header.Timestamp
	}

	header := &types.Header{
		Number:    api.backend.CurrentBlockNumber(),
		Timestamp: blockTime,
	}

	// Use temporary StateDBAdapter on the current state
	adapter := vm.NewStateDBAdapter(stateDB)
	result, err := vm.ApplyTransaction(sender, tx, header, adapter)
	if err != nil {
		return "", fmt.Errorf("evm simulation error: %w", err)
	}

	if result.Status == 0 {
		return "", fmt.Errorf("execution reverted: %v", result.Err)
	}

	return "0x" + hex.EncodeToString(result.ReturnData), nil
}

// GetBlockByNumber retrieves a block by number, returning block header metadata and tx list.
func (api *NodeAPI) GetBlockByNumber(params json.RawMessage) (interface{}, error) {
	var args []interface{}
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return nil, errors.New("invalid parameters: expected [blockNumber, fullTx]")
	}

	var blockNum uint64
	switch v := args[0].(type) {
	case string:
		clean := strings.TrimSpace(v)
		if clean == "latest" || clean == "pending" || clean == "" {
			blockNum = api.backend.CurrentBlockNumber()
		} else if clean == "earliest" {
			blockNum = 0
		} else {
			cleanHex := strings.TrimPrefix(clean, "0x")
			cleanHex = strings.TrimPrefix(cleanHex, "0X")
			n, err := strconv.ParseUint(cleanHex, 16, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid block number hex %s: %w", clean, err)
			}
			blockNum = n
		}
	case float64:
		blockNum = uint64(v)
	default:
		blockNum = api.backend.CurrentBlockNumber()
	}

	fullTx := false
	if len(args) > 1 {
		if b, ok := args[1].(bool); ok {
			fullTx = b
		}
	}

	block := api.backend.GetBlockByNumber(blockNum)
	if block == nil {
		return nil, nil
	}

	txList := make([]interface{}, 0, len(block.Transactions))
	for i, tx := range block.Transactions {
		if fullTx {
			sender, _ := tx.Sender()
			txObj := map[string]interface{}{
				"hash":             tx.Hash().Hex(),
				"nonce":            fmt.Sprintf("0x%x", tx.Nonce),
				"blockHash":        block.Hash().Hex(),
				"blockNumber":      fmt.Sprintf("0x%x", block.Header.Number),
				"transactionIndex": fmt.Sprintf("0x%x", i),
				"from":             sender.Hex(),
				"value":            fmt.Sprintf("0x%x", tx.Value),
				"gas":              fmt.Sprintf("0x%x", tx.GasLimit),
				"gasPrice":         fmt.Sprintf("0x%x", tx.GasPrice),
				"input":            "0x" + hex.EncodeToString(tx.Data),
			}
			if tx.To != nil {
				txObj["to"] = tx.To.Hex()
			} else {
				txObj["to"] = nil
			}
			txList = append(txList, txObj)
		} else {
			txList = append(txList, tx.Hash().Hex())
		}
	}

	res := map[string]interface{}{
		"number":           fmt.Sprintf("0x%x", block.Header.Number),
		"hash":             block.Hash().Hex(),
		"parentHash":       block.Header.ParentHash.Hex(),
		"stateRoot":        block.Header.StateRoot.Hex(),
		"transactionsRoot": block.Header.TxRoot.Hex(),
		"timestamp":        fmt.Sprintf("0x%x", block.Header.Timestamp),
		"transactions":     txList,
	}

	return res, nil
}

// GetTransactionReceipt returns confirmation status and metadata for a mined transaction.
func (api *NodeAPI) GetTransactionReceipt(params json.RawMessage) (interface{}, error) {
	var args []string
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return nil, errors.New("invalid parameters: expected [txHash]")
	}

	txHash, err := types.HexToHash(args[0])
	if err != nil {
		return nil, fmt.Errorf("invalid tx hash: %w", err)
	}

	curHeight := api.backend.CurrentBlockNumber()
	for h := curHeight; ; h-- {
		blk := api.backend.GetBlockByNumber(h)
		if blk != nil {
			for idx, tx := range blk.Transactions {
				if tx.Hash() == txHash {
					sender, _ := tx.Sender()
					receipt := map[string]interface{}{
						"transactionHash":   tx.Hash().Hex(),
						"transactionIndex":  fmt.Sprintf("0x%x", idx),
						"blockHash":         blk.Hash().Hex(),
						"blockNumber":       fmt.Sprintf("0x%x", blk.Header.Number),
						"from":              sender.Hex(),
						"status":            "0x1",
						"gasUsed":           fmt.Sprintf("0x%x", tx.GasLimit),
						"cumulativeGasUsed": fmt.Sprintf("0x%x", tx.GasLimit),
					}
					if tx.To != nil {
						receipt["to"] = tx.To.Hex()
						receipt["contractAddress"] = nil
					} else {
						contractAddr := types.CreateAddress(sender, tx.Nonce)
						receipt["to"] = nil
						receipt["contractAddress"] = contractAddr.Hex()
					}
					return receipt, nil
				}
			}
		}
		if h == 0 {
			break
		}
	}

	return nil, nil
}

// GetTransactionByHash retrieves a transaction either from finalized blocks or from the pending mempool.
func (api *NodeAPI) GetTransactionByHash(params json.RawMessage) (interface{}, error) {
	var args []string
	if err := json.Unmarshal(params, &args); err != nil || len(args) < 1 {
		return nil, errors.New("invalid parameters: expected [txHash]")
	}

	txHash, err := types.HexToHash(args[0])
	if err != nil {
		return nil, fmt.Errorf("invalid tx hash: %w", err)
	}

	// 1. Check confirmed blocks
	curHeight := api.backend.CurrentBlockNumber()
	for h := curHeight; ; h-- {
		blk := api.backend.GetBlockByNumber(h)
		if blk != nil {
			for idx, tx := range blk.Transactions {
				if tx.Hash() == txHash {
					sender, _ := tx.Sender()
					txObj := map[string]interface{}{
						"hash":             tx.Hash().Hex(),
						"nonce":            fmt.Sprintf("0x%x", tx.Nonce),
						"blockHash":        blk.Hash().Hex(),
						"blockNumber":      fmt.Sprintf("0x%x", blk.Header.Number),
						"transactionIndex": fmt.Sprintf("0x%x", idx),
						"from":             sender.Hex(),
						"value":            fmt.Sprintf("0x%x", tx.Value),
						"gas":              fmt.Sprintf("0x%x", tx.GasLimit),
						"gasPrice":         fmt.Sprintf("0x%x", tx.GasPrice),
						"input":            "0x" + hex.EncodeToString(tx.Data),
					}
					if tx.To != nil {
						txObj["to"] = tx.To.Hex()
					} else {
						txObj["to"] = nil
					}
					return txObj, nil
				}
			}
		}
		if h == 0 {
			break
		}
	}

	// 2. Check pending mempool
	pool := api.backend.GetTxPool()
	if pool != nil {
		if tx := pool.Get(txHash); tx != nil {
			sender, _ := tx.Sender()
			txObj := map[string]interface{}{
				"hash":             tx.Hash().Hex(),
				"nonce":            fmt.Sprintf("0x%x", tx.Nonce),
				"blockHash":        nil,
				"blockNumber":      nil,
				"transactionIndex": nil,
				"from":             sender.Hex(),
				"value":            fmt.Sprintf("0x%x", tx.Value),
				"gas":              fmt.Sprintf("0x%x", tx.GasLimit),
				"gasPrice":         fmt.Sprintf("0x%x", tx.GasPrice),
				"input":            "0x" + hex.EncodeToString(tx.Data),
			}
			if tx.To != nil {
				txObj["to"] = tx.To.Hex()
			} else {
				txObj["to"] = nil
			}
			return txObj, nil
		}
	}

	return nil, nil
}

// GetNodeStats returns detailed runtime metrics for the node.
func (api *NodeAPI) GetNodeStats() (*NodeStats, error) {
	if provider, ok := api.backend.(TelemetryProvider); ok {
		return provider.GetNodeStats(), nil
	}

	// Fallback using ChainBackend methods
	currentHeight := api.backend.CurrentBlockNumber()
	latestBlk := api.backend.GetBlockByNumber(currentHeight)
	stateRoot := "0x0"
	blkHash := "0x0"
	var blkTime uint64
	if latestBlk != nil {
		stateRoot = latestBlk.Header.StateRoot.Hex()
		blkHash = latestBlk.Hash().Hex()
		blkTime = latestBlk.Header.Timestamp
	}

	pendingCount := 0
	if pool := api.backend.GetTxPool(); pool != nil {
		pendingCount = pool.Count()
	}

	stats := &NodeStats{
		NodeID:          "Node-0",
		BlockHeight:     currentHeight,
		StateRoot:       stateRoot,
		LatestBlockHash: blkHash,
		BlockTimestamp:  blkTime,
		ConsensusView:   currentHeight,
		ConsensusState:  "Commit",
		CommitLatencyMs: 420,
		MempoolPending:  pendingCount,
		PeerCount:       3,
		UptimeSeconds:   time.Now().Unix(),
	}
	return stats, nil
}

// GetClusterStats aggregates health metrics from all 4 cluster nodes.
func (api *NodeAPI) GetClusterStats() ([]map[string]interface{}, error) {
	clusterNodes := []struct {
		ID   string `json:"id"`
		Port int    `json:"port"`
		Role string `json:"role"`
	}{
		{ID: "Node 0 (Validator 1)", Port: 8545, Role: "Validator / Leader"},
		{ID: "Node 1 (Validator 2)", Port: 8546, Role: "Validator"},
		{ID: "Node 2 (Validator 3)", Port: 8547, Role: "Validator"},
		{ID: "Node 3 (Validator 4)", Port: 8548, Role: "Validator"},
	}

	results := make([]map[string]interface{}, len(clusterNodes))
	for i, n := range clusterNodes {
		nodeInfo := map[string]interface{}{
			"id":     n.ID,
			"port":   n.Port,
			"rpcUrl": fmt.Sprintf("http://127.0.0.1:%d", n.Port),
			"role":   n.Role,
			"online": false,
			"height": uint64(0),
			"peers":  0,
		}

		// Quick check (try localhost first, then Docker service hostname)
		client := http.Client{Timeout: 300 * time.Millisecond}
		reqBody := `{"jsonrpc":"2.0","method":"eth_blockNumber","params":[],"id":1}`
		urls := []string{
			fmt.Sprintf("http://127.0.0.1:%d", n.Port),
			fmt.Sprintf("http://validator-%d:%d", i+1, n.Port),
		}
		for _, targetURL := range urls {
			resp, err := client.Post(targetURL, "application/json", strings.NewReader(reqBody))
			if err == nil {
				var rpcResp struct {
					Result string `json:"result"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err == nil && rpcResp.Result != "" {
					h, _ := strconv.ParseUint(strings.TrimPrefix(rpcResp.Result, "0x"), 16, 64)
					nodeInfo["online"] = true
					nodeInfo["height"] = h
					_ = resp.Body.Close()
					break
				}
				_ = resp.Body.Close()
			}
		}

		results[i] = nodeInfo
	}

	return results, nil
}


