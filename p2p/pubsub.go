package p2p

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"

	"chainRWA/core/consensus"
	"chainRWA/core/types"
)

// Standard topic names for ChainRWA GossipSub network
const (
	TopicTx        = "chainrwa/tx/1.0.0"
	TopicConsensus = "chainrwa/consensus/1.0.0"
	TopicBlock     = "chainrwa/block/1.0.0"
)

// ConsensusPayloadType distinguishes proposals from votes on the consensus gossip channel.
type ConsensusPayloadType string

const (
	PayloadTypeProposal ConsensusPayloadType = "proposal"
	PayloadTypeVote     ConsensusPayloadType = "vote"
)

// ConsensusMessage carries either a block proposal or a BFT vote over the consensus topic.
type ConsensusMessage struct {
	Type     ConsensusPayloadType         `json:"type"`
	Proposal *consensus.Proposal          `json:"proposal,omitempty"`
	Vote     *consensus.Vote              `json:"vote,omitempty"`
}

// BlockMessage carries an irrevocably committed block along with its cryptographic CommitCertificate.
type BlockMessage struct {
	Block       *types.Block                 `json:"block"`
	Certificate *consensus.CommitCertificate `json:"certificate"`
}

// PubSubHandlers defines callbacks invoked upon receiving verified messages from GossipSub.
type PubSubHandlers struct {
	OnTransaction func(tx *types.Transaction, sender peer.ID)
	OnConsensus   func(msg *ConsensusMessage, sender peer.ID)
	OnBlock       func(msg *BlockMessage, sender peer.ID)
}

// PubSubManager manages GossipSub router instances, topic subscriptions, and message deduplication.
type PubSubManager struct {
	ctx           context.Context
	cancel        context.CancelFunc
	host          host.Host
	ps            *pubsub.PubSub
	handlers      PubSubHandlers

	// Active topics and subscriptions
	topicsMu      sync.RWMutex
	topics        map[string]*pubsub.Topic
	subscriptions map[string]*pubsub.Subscription

	// Message deduplication cache to prevent re-processing and amplification loops
	seenMu        sync.Mutex
	seenMessages  map[string]struct{}
	seenOrder     []string
	maxSeen       int
}

// NewPubSubManager initializes the GossipSub router and message handlers.
func NewPubSubManager(ctx context.Context, h host.Host, handlers PubSubHandlers) (*PubSubManager, error) {
	ctx, cancel := context.WithCancel(ctx)

	// Create GossipSub router with flood publishing enabled to eliminate mesh warmup drops
	ps, err := pubsub.NewGossipSub(ctx, h, pubsub.WithFloodPublish(true))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to initialize GossipSub: %w", err)
	}

	pm := &PubSubManager{
		ctx:           ctx,
		cancel:        cancel,
		host:          h,
		ps:            ps,
		handlers:      handlers,
		topics:        make(map[string]*pubsub.Topic),
		subscriptions: make(map[string]*pubsub.Subscription),
		seenMessages:  make(map[string]struct{}),
		seenOrder:     make([]string, 0, 5000),
		maxSeen:       5000,
	}

	// Join and subscribe to standard network topics
	if err := pm.joinAndSubscribe(TopicTx, pm.handleTxMessage); err != nil {
		pm.Close()
		return nil, err
	}
	if err := pm.joinAndSubscribe(TopicConsensus, pm.handleConsensusMessage); err != nil {
		pm.Close()
		return nil, err
	}
	if err := pm.joinAndSubscribe(TopicBlock, pm.handleBlockMessage); err != nil {
		pm.Close()
		return nil, err
	}

	return pm, nil
}

// SelfID returns the peer ID of the local host.
func (pm *PubSubManager) SelfID() peer.ID {
	return pm.host.ID()
}

// joinAndSubscribe joins a topic, creates a subscription, and spawns a background event loop.
func (pm *PubSubManager) joinAndSubscribe(topicName string, handler func([]byte, peer.ID)) error {
	pm.topicsMu.Lock()
	defer pm.topicsMu.Unlock()

	topic, err := pm.ps.Join(topicName)
	if err != nil {
		return fmt.Errorf("failed to join topic %s: %w", topicName, err)
	}

	sub, err := topic.Subscribe()
	if err != nil {
		return fmt.Errorf("failed to subscribe to topic %s: %w", topicName, err)
	}

	pm.topics[topicName] = topic
	pm.subscriptions[topicName] = sub

	go pm.subscriptionLoop(sub, handler)
	return nil
}

// subscriptionLoop runs continuously reading messages from a topic subscription.
func (pm *PubSubManager) subscriptionLoop(sub *pubsub.Subscription, handler func([]byte, peer.ID)) {
	for {
		msg, err := sub.Next(pm.ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || pm.ctx.Err() != nil {
				return
			}
			continue
		}

		// Discard messages broadcasted by this node itself
		if msg.ReceivedFrom == pm.host.ID() {
			continue
		}

		// Check and mark message deduplication
		if !pm.markSeen(msg.Data) {
			continue // Already processed
		}

		handler(msg.Data, msg.ReceivedFrom)
	}
}

// markSeen tracks message content hashes, returning true if this message is new.
func (pm *PubSubManager) markSeen(data []byte) bool {
	sum := sha256.Sum256(data)
	hashKey := hex.EncodeToString(sum[:])

	pm.seenMu.Lock()
	defer pm.seenMu.Unlock()

	if _, exists := pm.seenMessages[hashKey]; exists {
		return false
	}

	pm.seenMessages[hashKey] = struct{}{}
	pm.seenOrder = append(pm.seenOrder, hashKey)

	// Prune oldest if cache exceeds max capacity
	if len(pm.seenOrder) > pm.maxSeen {
		evict := pm.seenOrder[0]
		pm.seenOrder = pm.seenOrder[1:]
		delete(pm.seenMessages, evict)
	}

	return true
}

// handleTxMessage processes raw transaction bytes from the tx topic.
func (pm *PubSubManager) handleTxMessage(data []byte, from peer.ID) {
	if pm.handlers.OnTransaction == nil {
		return
	}

	var tx types.Transaction
	if err := json.Unmarshal(data, &tx); err != nil {
		return
	}

	pm.handlers.OnTransaction(&tx, from)
}

// handleConsensusMessage processes consensus proposals and votes.
func (pm *PubSubManager) handleConsensusMessage(data []byte, from peer.ID) {
	if pm.handlers.OnConsensus == nil {
		return
	}

	var msg ConsensusMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}

	pm.handlers.OnConsensus(&msg, from)
}

// handleBlockMessage processes finalized blocks.
func (pm *PubSubManager) handleBlockMessage(data []byte, from peer.ID) {
	if pm.handlers.OnBlock == nil {
		return
	}

	var msg BlockMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}

	pm.handlers.OnBlock(&msg, from)
}

// PublishTransaction gossips an unconfirmed transaction to all network peers.
func (pm *PubSubManager) PublishTransaction(tx *types.Transaction) error {
	data, err := json.Marshal(tx)
	if err != nil {
		return fmt.Errorf("failed to encode transaction: %w", err)
	}
	pm.markSeen(data) // Mark as seen locally to prevent processing on loopback
	return pm.publish(TopicTx, data)
}

// PublishProposal gossips a candidate block proposal to validators.
func (pm *PubSubManager) PublishProposal(prop *consensus.Proposal) error {
	msg := ConsensusMessage{
		Type:     PayloadTypeProposal,
		Proposal: prop,
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to encode proposal message: %w", err)
	}
	pm.markSeen(data)
	return pm.publish(TopicConsensus, data)
}

// PublishVote gossips a PREVOTE or PRECOMMIT vote to validators.
func (pm *PubSubManager) PublishVote(v *consensus.Vote) error {
	msg := ConsensusMessage{
		Type: PayloadTypeVote,
		Vote: v,
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to encode vote message: %w", err)
	}
	pm.markSeen(data)
	return pm.publish(TopicConsensus, data)
}

// PublishBlock gossips a finalized block and its CommitCertificate.
func (pm *PubSubManager) PublishBlock(block *types.Block, cert *consensus.CommitCertificate) error {
	msg := BlockMessage{
		Block:       block,
		Certificate: cert,
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to encode block message: %w", err)
	}
	pm.markSeen(data)
	return pm.publish(TopicBlock, data)
}

// publish writes serialized bytes to the requested topic.
func (pm *PubSubManager) publish(topicName string, data []byte) error {
	pm.topicsMu.RLock()
	topic, ok := pm.topics[topicName]
	pm.topicsMu.RUnlock()

	if !ok {
		return fmt.Errorf("topic %s is not active", topicName)
	}

	return topic.Publish(pm.ctx, data)
}

// Close shuts down all subscriptions, topics, and the GossipSub router.
func (pm *PubSubManager) Close() error {
	pm.cancel()

	pm.topicsMu.Lock()
	defer pm.topicsMu.Unlock()

	for _, sub := range pm.subscriptions {
		sub.Cancel()
	}
	for _, topic := range pm.topics {
		_ = topic.Close()
	}

	return nil
}
