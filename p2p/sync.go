package p2p

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"

	"chainRWA/core/consensus"
	"chainRWA/core/engine"
	"chainRWA/core/types"
)

// SyncProtocolID is the libp2p protocol identifier for direct historical chain synchronization.
const SyncProtocolID = protocol.ID("/chainrwa/sync/1.0.0")

// GetBlocksRequest specifies a continuous height range of historical blocks requested by a peer.
type GetBlocksRequest struct {
	From uint64 `json:"from"`
	To   uint64 `json:"to"`
}

// GetBlocksResponse delivers an ordered slice of blocks and finality certificates.
type GetBlocksResponse struct {
	Blocks       []*types.Block                 `json:"blocks"`
	Certificates []*consensus.CommitCertificate `json:"certificates"`
	Error        string                         `json:"error,omitempty"`
}

// SyncService handles inbound block requests and enables outbound historical synchronizations.
type SyncService struct {
	host       host.Host
	blockchain *engine.Blockchain
}

// NewSyncService creates and registers the sync protocol stream handler on the libp2p host.
func NewSyncService(h host.Host, bc *engine.Blockchain) *SyncService {
	s := &SyncService{
		host:       h,
		blockchain: bc,
	}
	h.SetStreamHandler(SyncProtocolID, s.handleStream)
	return s
}

// handleStream processes an inbound sync stream from a requesting peer.
func (s *SyncService) handleStream(stream network.Stream) {
	defer stream.Close()

	// Set deadline for read and write
	_ = stream.SetDeadline(time.Now().Add(30 * time.Second))

	var req GetBlocksRequest
	decoder := json.NewDecoder(stream)
	if err := decoder.Decode(&req); err != nil {
		_ = json.NewEncoder(stream).Encode(GetBlocksResponse{Error: "invalid request payload: " + err.Error()})
		return
	}

	currentHeight := s.blockchain.Height()
	if req.From > currentHeight {
		_ = json.NewEncoder(stream).Encode(GetBlocksResponse{
			Blocks:       []*types.Block{},
			Certificates: []*consensus.CommitCertificate{},
		})
		return
	}

	to := req.To
	if to > currentHeight {
		to = currentHeight
	}
	// Cap maximum batch size to 500 blocks per request
	if to-req.From > 500 {
		to = req.From + 500
	}

	blocks := make([]*types.Block, 0, to-req.From+1)
	certs := make([]*consensus.CommitCertificate, 0, to-req.From+1)

	for h := req.From; h <= to; h++ {
		blk := s.blockchain.GetBlockByNumber(h)
		if blk == nil {
			break
		}
		blocks = append(blocks, blk)
		cert := s.blockchain.GetCommitCertificate(blk.Hash())
		certs = append(certs, cert)
	}

	resp := GetBlocksResponse{
		Blocks:       blocks,
		Certificates: certs,
	}

	_ = json.NewEncoder(stream).Encode(resp)
}

// FetchBlocks opens a direct libp2p stream to targetPeer and fetches a range of blocks.
func (s *SyncService) FetchBlocks(ctx context.Context, targetPeer peer.ID, from, to uint64) (*GetBlocksResponse, error) {
	stream, err := s.host.NewStream(ctx, targetPeer, SyncProtocolID)
	if err != nil {
		return nil, fmt.Errorf("failed to open sync stream to peer %s: %w", targetPeer, err)
	}
	defer stream.Close()

	_ = stream.SetDeadline(time.Now().Add(30 * time.Second))

	req := GetBlocksRequest{From: from, To: to}
	if err := json.NewEncoder(stream).Encode(req); err != nil {
		return nil, fmt.Errorf("failed to send sync request: %w", err)
	}

	var resp GetBlocksResponse
	if err := json.NewDecoder(stream).Decode(&resp); err != nil {
		return nil, fmt.Errorf("failed to decode sync response: %w", err)
	}

	if resp.Error != "" {
		return nil, fmt.Errorf("peer returned sync error: %s", resp.Error)
	}

	return &resp, nil
}
