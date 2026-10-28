package rpc_test

import (
	"bytes"
	"crypto/ecdsa"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/gorilla/websocket"

	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/storage"
	"chainRWA/core/types"
	"chainRWA/rpc"
)

type mockBackend struct {
	chainID     *big.Int
	blockNumber uint64
	stateDB     *state.StateDB
	txPool      *mempool.TxPool
}

func (m *mockBackend) ChainID() *big.Int                { return m.chainID }
func (m *mockBackend) CurrentBlockNumber() uint64        { return m.blockNumber }
func (m *mockBackend) GetBalance(a types.Address) *big.Int { return m.stateDB.GetBalance(a) }
func (m *mockBackend) GetNonce(a types.Address) uint64    { return m.stateDB.GetNonce(a) }
func (m *mockBackend) GetStateDB() *state.StateDB        { return m.stateDB }
func (m *mockBackend) GetTxPool() *mempool.TxPool        { return m.txPool }
func (m *mockBackend) GetBlockByNumber(n uint64) *types.Block { return nil }

func setupTestRPCServer(t *testing.T) (*rpc.Server, *mockBackend, types.Address, *ecdsa.PrivateKey) {
	memStore := storage.NewMemoryStore()
	stateDB, err := state.New(types.ZeroHash, memStore)
	if err != nil {
		t.Fatalf("failed to init state: %v", err)
	}

	privKey, err := crypto.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	sender := types.Address(crypto.PubkeyToAddress(privKey.PublicKey))

	// Fund sender with 50 ETH
	stateDB.SetBalance(sender, new(big.Int).Mul(big.NewInt(50), big.NewInt(1e18)))
	stateDB.SetNonce(sender, 0)

	pool := mempool.NewTxPool(mempool.DefaultTxPoolConfig, stateDB)

	backend := &mockBackend{
		chainID:     big.NewInt(1911), // 0x777
		blockNumber: 42,
		stateDB:     stateDB,
		txPool:      pool,
	}

	api := rpc.NewNodeAPI(backend)
	srv := rpc.NewServer(api)

	// Bind to an ephemeral port
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("failed to start rpc server: %v", err)
	}

	return srv, backend, sender, privKey
}

func sendHTTPRequest(url, method string, params []interface{}) (map[string]interface{}, error) {
	payload := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
		"id":      1,
	}
	body, _ := json.Marshal(payload)

	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var res map[string]interface{}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res, nil
}

func TestJSONRPCHTTPCalls(t *testing.T) {
	srv, _, sender, privKey := setupTestRPCServer(t)
	defer srv.Stop()

	url := srv.URL()

	// 1. eth_chainId
	res, err := sendHTTPRequest(url, "eth_chainId", []interface{}{})
	if err != nil {
		t.Fatalf("eth_chainId failed: %v", err)
	}
	if res["result"] != "0x777" {
		t.Errorf("expected chainId 0x777, got %v", res["result"])
	}

	// 2. eth_blockNumber
	res, err = sendHTTPRequest(url, "eth_blockNumber", []interface{}{})
	if err != nil {
		t.Fatalf("eth_blockNumber failed: %v", err)
	}
	if res["result"] != "0x2a" { // 42 in hex
		t.Errorf("expected blockNumber 0x2a, got %v", res["result"])
	}

	// 3. eth_getBalance
	res, err = sendHTTPRequest(url, "eth_getBalance", []interface{}{sender.Hex(), "latest"})
	if err != nil {
		t.Fatalf("eth_getBalance failed: %v", err)
	}
	if res["result"] == nil {
		t.Errorf("expected non-nil balance result")
	}

	// 4. eth_getTransactionCount
	res, err = sendHTTPRequest(url, "eth_getTransactionCount", []interface{}{sender.Hex(), "latest"})
	if err != nil {
		t.Fatalf("eth_getTransactionCount failed: %v", err)
	}
	if res["result"] != "0x0" {
		t.Errorf("expected nonce 0x0, got %v", res["result"])
	}

	// 5. eth_sendRawTransaction
	to := types.MustHexToAddress("0x9999999999999999999999999999999999999999")
	tx := types.NewTransaction(0, to, big.NewInt(1_000_000), 21000, big.NewInt(2_000_000_000), nil)
	_ = tx.Sign(privKey)
	rawHex, err := tx.EncodeHex()
	if err != nil {
		t.Fatalf("failed to encode raw hex tx: %v", err)
	}

	res, err = sendHTTPRequest(url, "eth_sendRawTransaction", []interface{}{rawHex})
	if err != nil {
		t.Fatalf("eth_sendRawTransaction failed: %v", err)
	}
	if res["error"] != nil {
		t.Fatalf("sendRawTransaction returned error: %v", res["error"])
	}
	if res["result"] != tx.Hash().Hex() {
		t.Errorf("expected tx hash %s, got %v", tx.Hash().Hex(), res["result"])
	}
}

func TestJSONRPCWebSocket(t *testing.T) {
	srv, _, _, _ := setupTestRPCServer(t)
	defer srv.Stop()

	wsURL := strings.Replace(srv.URL(), "http://", "ws://", 1) + "/ws"

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("failed to dial websocket: %v", err)
	}
	defer conn.Close()

	// Send eth_chainId over websocket
	req := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "eth_chainId",
		"params":  []interface{}{},
		"id":      100,
	}
	if err := conn.WriteJSON(req); err != nil {
		t.Fatalf("failed to write json to websocket: %v", err)
	}

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var resp map[string]interface{}
	if err := conn.ReadJSON(&resp); err != nil {
		t.Fatalf("failed to read json from websocket: %v", err)
	}

	if resp["result"] != "0x777" {
		t.Errorf("expected websocket result 0x777, got %v", resp["result"])
	}
}
