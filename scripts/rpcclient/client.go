package rpcclient

import (
	"bytes"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/core/types"
)

// DefaultFunderPrivateKey is the pre-funded account defined in GenesisAlloc.
const DefaultFunderPrivateKey = "9999999999999999999999999999999999999999999999999999999999999999"

// Client interacts with a ChainRWA JSON-RPC HTTP server.
type Client struct {
	url        string
	httpClient *http.Client
}

// NewClient creates a new JSON-RPC client targeting url (e.g. "http://127.0.0.1:8545").
func NewClient(url string) *Client {
	return &Client{
		url: strings.TrimRight(url, "/"),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

type jsonRPCRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	Method  string        `json:"method"`
	Params  []interface{} `json:"params"`
	ID      int           `json:"id"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	ID int `json:"id"`
}

// Call performs a raw JSON-RPC invocation.
func (c *Client) Call(method string, params ...interface{}) (json.RawMessage, error) {
	reqBody := jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
		ID:      1,
	}

	raw, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to encode request: %w", err)
	}

	resp, err := c.httpClient.Post(c.url, "application/json", bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("rpc HTTP error: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, fmt.Errorf("failed to parse rpc response: %w", err)
	}

	if rpcResp.Error != nil {
		return nil, fmt.Errorf("rpc server error (%d): %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}

	return rpcResp.Result, nil
}

// BlockNumber returns the current blockchain height.
func (c *Client) BlockNumber() (uint64, error) {
	res, err := c.Call("eth_blockNumber")
	if err != nil {
		return 0, err
	}
	var hexStr string
	if err := json.Unmarshal(res, &hexStr); err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimPrefix(hexStr, "0x"), 16, 64)
}

// GetNonce retrieves the account's confirmed transaction count.
func (c *Client) GetNonce(addr types.Address) (uint64, error) {
	res, err := c.Call("eth_getTransactionCount", addr.Hex(), "latest")
	if err != nil {
		return 0, err
	}
	var hexStr string
	if err := json.Unmarshal(res, &hexStr); err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimPrefix(hexStr, "0x"), 16, 64)
}

// GetBalance retrieves account balance in wei.
func (c *Client) GetBalance(addr types.Address) (*big.Int, error) {
	res, err := c.Call("eth_getBalance", addr.Hex(), "latest")
	if err != nil {
		return nil, err
	}
	var hexStr string
	if err := json.Unmarshal(res, &hexStr); err != nil {
		return nil, err
	}
	clean := strings.TrimPrefix(hexStr, "0x")
	bal := new(big.Int)
	bal.SetString(clean, 16)
	return bal, nil
}

// SendTransaction signs and broadcasts a transaction.
func (c *Client) SendTransaction(key *ecdsa.PrivateKey, to *types.Address, value *big.Int, gasLimit uint64, gasPrice *big.Int, data []byte) (types.Hash, error) {
	sender := types.Address(crypto.PubkeyToAddress(key.PublicKey))
	nonce, err := c.GetNonce(sender)
	if err != nil {
		return types.ZeroHash, fmt.Errorf("failed to get nonce: %w", err)
	}

	var tx *types.Transaction
	if to == nil {
		tx = types.NewContractCreation(nonce, value, gasLimit, gasPrice, data)
	} else {
		tx = types.NewTransaction(nonce, *to, value, gasLimit, gasPrice, data)
	}

	if err := tx.Sign(key); err != nil {
		return types.ZeroHash, fmt.Errorf("failed to sign tx: %w", err)
	}

	encoded, err := tx.EncodeHex()
	if err != nil {
		return types.ZeroHash, fmt.Errorf("failed to encode tx: %w", err)
	}

	res, err := c.Call("eth_sendRawTransaction", encoded)
	if err != nil {
		return types.ZeroHash, err
	}

	var txHashStr string
	_ = json.Unmarshal(res, &txHashStr)
	return types.HexToHash(txHashStr)
}

// SendPreparedTransaction signs and broadcasts with explicit nonce.
func (c *Client) SendPreparedTransaction(key *ecdsa.PrivateKey, nonce uint64, to *types.Address, value *big.Int, gasLimit uint64, gasPrice *big.Int, data []byte) (types.Hash, error) {
	var tx *types.Transaction
	if to == nil {
		tx = types.NewContractCreation(nonce, value, gasLimit, gasPrice, data)
	} else {
		tx = types.NewTransaction(nonce, *to, value, gasLimit, gasPrice, data)
	}

	if err := tx.Sign(key); err != nil {
		return types.ZeroHash, fmt.Errorf("failed to sign tx: %w", err)
	}

	encoded, err := tx.EncodeHex()
	if err != nil {
		return types.ZeroHash, fmt.Errorf("failed to encode tx: %w", err)
	}

	res, err := c.Call("eth_sendRawTransaction", encoded)
	if err != nil {
		return types.ZeroHash, err
	}

	var txHashStr string
	_ = json.Unmarshal(res, &txHashStr)
	return types.HexToHash(txHashStr)
}

// Receipt holds mined transaction receipt information.
type Receipt struct {
	TransactionHash string `json:"transactionHash"`
	BlockHash       string `json:"blockHash"`
	BlockNumber     string `json:"blockNumber"`
	From            string `json:"from"`
	To              string `json:"to"`
	ContractAddress string `json:"contractAddress"`
	Status          string `json:"status"`
	GasUsed         string `json:"gasUsed"`
}

// GetReceipt queries a transaction receipt.
func (c *Client) GetReceipt(txHash types.Hash) (*Receipt, error) {
	res, err := c.Call("eth_getTransactionReceipt", txHash.Hex())
	if err != nil {
		return nil, err
	}
	if string(res) == "null" || len(res) == 0 {
		return nil, nil
	}
	var r Receipt
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// WaitForReceipt polls until the transaction receipt is returned or timeout occurs.
func (c *Client) WaitForReceipt(txHash types.Hash, timeout time.Duration) (*Receipt, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		r, err := c.GetReceipt(txHash)
		if err == nil && r != nil {
			return r, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return nil, errors.New("timed out waiting for transaction receipt")
}

// EthCall executes a read-only EVM simulation.
func (c *Client) EthCall(from, to types.Address, data []byte) ([]byte, error) {
	fromHex := from.Hex()
	toHex := to.Hex()
	dataHex := "0x" + hex.EncodeToString(data)

	callObj := map[string]string{
		"from": fromHex,
		"to":   toHex,
		"data": dataHex,
	}

	res, err := c.Call("eth_call", callObj, "latest")
	if err != nil {
		return nil, err
	}

	var retHex string
	if err := json.Unmarshal(res, &retHex); err != nil {
		return nil, err
	}

	clean := strings.TrimPrefix(retHex, "0x")
	return hex.DecodeString(clean)
}

// BlockData represents parsed block information.
type BlockData struct {
	Number           string   `json:"number"`
	Hash             string   `json:"hash"`
	ParentHash       string   `json:"parentHash"`
	StateRoot        string   `json:"stateRoot"`
	TransactionsRoot string   `json:"transactionsRoot"`
	Timestamp        string   `json:"timestamp"`
	Transactions     []string `json:"transactions"`
}

// GetBlockByNumber queries a block by height.
func (c *Client) GetBlockByNumber(number uint64) (*BlockData, error) {
	res, err := c.Call("eth_getBlockByNumber", fmt.Sprintf("0x%x", number), false)
	if err != nil {
		return nil, err
	}
	if string(res) == "null" || len(res) == 0 {
		return nil, nil
	}
	var b BlockData
	if err := json.Unmarshal(res, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// ParsePrivateKey loads an ECDSA private key from hex string.
func ParsePrivateKey(hexKey string) (*ecdsa.PrivateKey, error) {
	clean := strings.TrimPrefix(hexKey, "0x")
	return crypto.HexToECDSA(clean)
}

// AddressFromKey returns the 20-byte address corresponding to an ECDSA key.
func AddressFromKey(key *ecdsa.PrivateKey) types.Address {
	return types.Address(crypto.PubkeyToAddress(key.PublicKey))
}

// ToCommonAddress converts types.Address to common.Address for ABI packing.
func ToCommonAddress(a types.Address) common.Address {
	return common.Address(a)
}
