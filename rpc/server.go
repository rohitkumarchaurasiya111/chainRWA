package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// JSONRPCRequest represents a JSON-RPC 2.0 request payload.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	ID      interface{}     `json:"id"`
}

// JSONRPCResponse represents a standard JSON-RPC 2.0 response.
type JSONRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	Result  interface{}   `json:"result,omitempty"`
	Error   *JSONRPCError `json:"error,omitempty"`
	ID      interface{}   `json:"id"`
}

// JSONRPCError represents an error object according to the JSON-RPC 2.0 spec.
type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow all cross-origin WebSocket connections
	},
}

// Server exposes an HTTP & WebSocket JSON-RPC 2.0 interface.
type Server struct {
	api        *NodeAPI
	httpServer *http.Server
	listener   net.Listener
	mu         sync.Mutex
	running    bool
}

// NewServer creates a new RPC server.
func NewServer(api *NodeAPI) *Server {
	return &Server{
		api: api,
	}
}

// Start binds and begins serving HTTP and WebSocket JSON-RPC requests.
func (s *Server) Start(addr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return fmt.Errorf("server is already running")
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to bind RPC listener on %s: %w", addr, err)
	}
	s.listener = ln

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRoot)
	mux.HandleFunc("/ws", s.handleWebSocket)
	mux.HandleFunc("/ws/telemetry", GetTelemetryHub().HandleWebSocket)

	var provider TelemetryProvider
	if p, ok := s.api.backend.(TelemetryProvider); ok {
		provider = p
	}
	mux.HandleFunc("/metrics", PrometheusMetricsHandler(provider))
	mux.HandleFunc("/api/stats", JSONStatsHandler(provider))
	mux.HandleFunc("/api/cluster", s.handleClusterStats)
	mux.HandleFunc("/api/contracts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "application/json")
		searchData := []string{".chainrwa/deployed_contracts.json", "../.chainrwa/deployed_contracts.json"}
		for _, p := range searchData {
			if data, err := os.ReadFile(p); err == nil {
				_, _ = w.Write(data)
				return
			}
		}
		http.Error(w, `{"error":"no deployed contracts"}`, http.StatusNotFound)
	})
	mux.HandleFunc("/dashboard/", s.handleDashboard)
	mux.HandleFunc("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dashboard/", http.StatusMovedPermanently)
	})

	s.httpServer = &http.Server{
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
	}
	s.running = true

	go func() {
		_ = s.httpServer.Serve(ln)
	}()

	return nil
}

// Stop gracefully shuts down the RPC server.
func (s *Server) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return nil
	}
	s.running = false

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	return s.httpServer.Shutdown(ctx)
}

// URL returns the bound listener address.
func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return fmt.Sprintf("http://%s", s.listener.Addr().String())
	}
	return ""
}

// handleRoot handles both HTTP POST JSON-RPC calls and WebSocket upgrades at root.
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	// Enable universal CORS
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	// Upgrade to WebSocket if requested
	if websocket.IsWebSocketUpgrade(r) {
		s.handleWebSocket(w, r)
		return
	}

	if r.Method == http.MethodGet {
		s.handleDashboard(w, r)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "JSON-RPC endpoint requires HTTP POST", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	respBytes := s.processRawPayload(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBytes)
}

// handleWebSocket manages interactive WebSocket subscriptions and queries.
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}

		respBytes := s.processRawPayload(msg)
		if err := conn.WriteMessage(websocket.TextMessage, respBytes); err != nil {
			break
		}
	}
}

// processRawPayload handles single or batch JSON-RPC requests.
func (s *Server) processRawPayload(data []byte) []byte {
	// Check for batch request (starts with '[')
	trimmed := data
	for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t' || trimmed[0] == '\n' || trimmed[0] == '\r') {
		trimmed = trimmed[1:]
	}

	if len(trimmed) > 0 && trimmed[0] == '[' {
		var requests []JSONRPCRequest
		if err := json.Unmarshal(data, &requests); err != nil {
			resp := JSONRPCResponse{
				JSONRPC: "2.0",
				Error:   &JSONRPCError{Code: -32700, Message: "Parse error"},
			}
			out, _ := json.Marshal(resp)
			return out
		}
		responses := make([]JSONRPCResponse, len(requests))
		for i, req := range requests {
			responses[i] = s.executeRequest(&req)
		}
		out, _ := json.Marshal(responses)
		return out
	}

	var req JSONRPCRequest
	if err := json.Unmarshal(data, &req); err != nil {
		resp := JSONRPCResponse{
			JSONRPC: "2.0",
			Error:   &JSONRPCError{Code: -32700, Message: "Parse error"},
		}
		out, _ := json.Marshal(resp)
		return out
	}

	resp := s.executeRequest(&req)
	out, _ := json.Marshal(resp)
	return out
}

func (s *Server) executeRequest(req *JSONRPCRequest) JSONRPCResponse {
	result, err := s.api.Handle(req.Method, req.Params)
	if err != nil {
		return JSONRPCResponse{
			JSONRPC: "2.0",
			Error: &JSONRPCError{
				Code:    -32000,
				Message: err.Error(),
			},
			ID: req.ID,
		}
	}
	return JSONRPCResponse{
		JSONRPC: "2.0",
		Result:  result,
		ID:      req.ID,
	}
}

func (s *Server) handleClusterStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	stats, err := s.api.GetClusterStats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(stats)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// Look for web directory relative to CWD or executable
	searchPaths := []string{"web", "../web", "../../web"}
	var targetDir string
	for _, p := range searchPaths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			targetDir = p
			break
		}
	}

	if targetDir == "" {
		http.Error(w, "ChainRWA Dashboard: 'web' directory not found.", http.StatusNotFound)
		return
	}

	subPath := strings.TrimPrefix(r.URL.Path, "/dashboard")
	subPath = strings.TrimPrefix(subPath, "/")
	if subPath == "" {
		http.ServeFile(w, r, filepath.Join(targetDir, "index.html"))
		return
	}

	if strings.HasPrefix(subPath, ".chainrwa/") {
		searchData := []string{".chainrwa", "../.chainrwa", "../../.chainrwa"}
		cleanRel := strings.TrimPrefix(subPath, ".chainrwa/")
		for _, d := range searchData {
			fp := filepath.Join(d, filepath.Clean(cleanRel))
			if fi, err := os.Stat(fp); err == nil && !fi.IsDir() {
				http.ServeFile(w, r, fp)
				return
			}
		}
	}

	filePath := filepath.Join(targetDir, filepath.Clean(subPath))
	if fi, err := os.Stat(filePath); err == nil && !fi.IsDir() {
		http.ServeFile(w, r, filePath)
		return
	}

	// Default fallback to index.html for SPA
	http.ServeFile(w, r, filepath.Join(targetDir, "index.html"))
}

