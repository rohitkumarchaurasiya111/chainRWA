package rpc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"chainRWA/core/types"
)

// NodeStats encapsulates real-time multi-dimensional node and consensus telemetry.
type NodeStats struct {
	NodeID            string        `json:"nodeId"`
	ValidatorAddress  types.Address `json:"validatorAddress"`
	BlockHeight       uint64        `json:"blockHeight"`
	StateRoot         string        `json:"stateRoot"`
	LatestBlockHash   string        `json:"latestBlockHash"`
	BlockTimestamp    uint64        `json:"blockTimestamp"`
	ConsensusView     uint64        `json:"consensusView"`
	ConsensusLeader   types.Address `json:"consensusLeader"`
	ConsensusState    string        `json:"consensusState"`
	CommitLatencyMs   int64         `json:"commitLatencyMs"`
	MempoolPending    int           `json:"mempoolPending"`
	PeerCount         int           `json:"peerCount"`
	ConnectedPeers    []string      `json:"connectedPeers"`
	GossipMessageRate float64       `json:"gossipMessageRate"`
	UptimeSeconds     int64         `json:"uptimeSeconds"`
}

// TelemetryEvent represents a broadcasted real-time WebSocket update.
type TelemetryEvent struct {
	Type      string      `json:"type"` // "block_commit", "consensus_stage", "mempool_update"
	Timestamp int64       `json:"timestamp"`
	Data      interface{} `json:"data"`
}

// TelemetryProvider allows the node or mock to provide telemetry data to the RPC layer.
type TelemetryProvider interface {
	GetNodeStats() *NodeStats
}

// TelemetryHub manages real-time WebSocket subscriptions and metrics publication.
type TelemetryHub struct {
	mu         sync.RWMutex
	clients    map[*websocket.Conn]bool
	broadcast  chan TelemetryEvent
	register   chan *websocket.Conn
	unregister chan *websocket.Conn
	history    []TelemetryEvent
	maxHistory int
	startTime  time.Time
}

var globalHub *TelemetryHub
var hubOnce sync.Once

// GetTelemetryHub returns the singleton telemetry hub.
func GetTelemetryHub() *TelemetryHub {
	hubOnce.Do(func() {
		globalHub = NewTelemetryHub()
		go globalHub.run()
	})
	return globalHub
}

// NewTelemetryHub constructs a new TelemetryHub.
func NewTelemetryHub() *TelemetryHub {
	return &TelemetryHub{
		clients:    make(map[*websocket.Conn]bool),
		broadcast:  make(chan TelemetryEvent, 256),
		register:   make(chan *websocket.Conn),
		unregister: make(chan *websocket.Conn),
		history:    make([]TelemetryEvent, 0, 100),
		maxHistory: 100,
		startTime:  time.Now(),
	}
}

func (h *TelemetryHub) run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				_ = client.Close()
			}
			h.mu.Unlock()

		case event := <-h.broadcast:
			h.mu.Lock()
			// Append to history ring buffer
			if len(h.history) >= h.maxHistory {
				h.history = h.history[1:]
			}
			h.history = append(h.history, event)

			payload, err := json.Marshal(event)
			if err == nil {
				for client := range h.clients {
					err := client.WriteMessage(websocket.TextMessage, payload)
					if err != nil {
						delete(h.clients, client)
						_ = client.Close()
					}
				}
			}
			h.mu.Unlock()
		}
	}
}

// Broadcast dispatches a typed telemetry event to all connected WebSocket clients.
func (h *TelemetryHub) Broadcast(eventType string, data interface{}) {
	event := TelemetryEvent{
		Type:      eventType,
		Timestamp: time.Now().UnixMilli(),
		Data:      data,
	}
	select {
	case h.broadcast <- event:
	default:
		// Non-blocking drop if channel is full
	}
}

// HandleWebSocket upgrades and attaches WebSocket telemetry subscribers.
func (h *TelemetryHub) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to upgrade websocket: %v", err), http.StatusBadRequest)
		return
	}

	h.register <- conn

	// Send recent history to newly connected client
	h.mu.RLock()
	for _, evt := range h.history {
		payload, _ := json.Marshal(evt)
		_ = conn.WriteMessage(websocket.TextMessage, payload)
	}
	h.mu.RUnlock()

	// Keep-alive read pump
	go func() {
		defer func() {
			h.unregister <- conn
		}()
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				break
			}
		}
	}()
}

// PrometheusMetricsHandler generates standard Prometheus-compatible metrics text.
func PrometheusMetricsHandler(provider TelemetryProvider) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		stats := &NodeStats{}
		if provider != nil {
			stats = provider.GetNodeStats()
		}

		fmt.Fprintf(w, "# HELP chainrwa_block_height Current finalized block height\n")
		fmt.Fprintf(w, "# TYPE chainrwa_block_height gauge\n")
		fmt.Fprintf(w, "chainrwa_block_height %d\n\n", stats.BlockHeight)

		fmt.Fprintf(w, "# HELP chainrwa_consensus_view Current BFT round view\n")
		fmt.Fprintf(w, "# TYPE chainrwa_consensus_view gauge\n")
		fmt.Fprintf(w, "chainrwa_consensus_view %d\n\n", stats.ConsensusView)

		fmt.Fprintf(w, "# HELP chainrwa_commit_latency_ms Last block commit latency in milliseconds\n")
		fmt.Fprintf(w, "# TYPE chainrwa_commit_latency_ms gauge\n")
		fmt.Fprintf(w, "chainrwa_commit_latency_ms %d\n\n", stats.CommitLatencyMs)

		fmt.Fprintf(w, "# HELP chainrwa_mempool_pending_txs Number of transactions in mempool\n")
		fmt.Fprintf(w, "# TYPE chainrwa_mempool_pending_txs gauge\n")
		fmt.Fprintf(w, "chainrwa_mempool_pending_txs %d\n\n", stats.MempoolPending)

		fmt.Fprintf(w, "# HELP chainrwa_peer_count Number of connected P2P peers\n")
		fmt.Fprintf(w, "# TYPE chainrwa_peer_count gauge\n")
		fmt.Fprintf(w, "chainrwa_peer_count %d\n\n", stats.PeerCount)

		fmt.Fprintf(w, "# HELP chainrwa_uptime_seconds Total node uptime in seconds\n")
		fmt.Fprintf(w, "# TYPE chainrwa_uptime_seconds counter\n")
		fmt.Fprintf(w, "chainrwa_uptime_seconds %d\n", stats.UptimeSeconds)
	}
}

// JSONStatsHandler serves the current node status as JSON.
func JSONStatsHandler(provider TelemetryProvider) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		stats := &NodeStats{}
		if provider != nil {
			stats = provider.GetNodeStats()
		}
		_ = json.NewEncoder(w).Encode(stats)
	}
}
