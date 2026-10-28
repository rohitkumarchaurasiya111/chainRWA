package consensus

import (
	"crypto/ecdsa"
	"errors"
	"fmt"
	"sync"
	"time"

	"chainRWA/core/types"
)

// RoundState describes the internal state machine progress within a view.
type RoundState int

const (
	StateNewRound RoundState = iota
	StatePropose
	StatePrevote
	StatePrecommit
	StateCommit
)

func (s RoundState) String() string {
	switch s {
	case StateNewRound:
		return "NewRound"
	case StatePropose:
		return "Propose"
	case StatePrevote:
		return "Prevote"
	case StatePrecommit:
		return "Precommit"
	case StateCommit:
		return "Commit"
	default:
		return "Unknown"
	}
}

// BlockExecutor provides an interface for the consensus engine to execute and verify blocks against state.
type BlockExecutor interface {
	VerifyAndExecute(block *types.Block) (types.Hash, error)
}

// ConsensusConfig configures timeouts and parameters for BFT consensus.
type ConsensusConfig struct {
	RoundTimeout time.Duration
}

// DefaultConsensusConfig provides baseline round timers.
var DefaultConsensusConfig = ConsensusConfig{
	RoundTimeout: 2000 * time.Millisecond,
}

// ConsensusEngine coordinates proposal generation, threshold vote accumulation, and block finalization.
type ConsensusEngine struct {
	mu       sync.RWMutex
	privKey  *ecdsa.PrivateKey
	address  types.Address
	valSet   *ValidatorSet
	config   ConsensusConfig
	executor BlockExecutor

	view  uint64
	state RoundState

	// Proposals: view -> Proposal
	proposals map[uint64]*Proposal

	// Votes: view -> VoteType -> validatorAddress -> Vote
	votes map[uint64]map[VoteType]map[types.Address]*Vote

	// Safety lock
	lockedBlock *types.Block
	lockedView  uint64

	// Polka & precommit tracking
	hasPrecommitted map[uint64]bool
	committedCert   *CommitCertificate
}

// NewConsensusEngine creates a new BFT consensus engine for a validator node.
func NewConsensusEngine(privKey *ecdsa.PrivateKey, address types.Address, valSet *ValidatorSet, executor BlockExecutor, cfg ConsensusConfig) *ConsensusEngine {
	if cfg.RoundTimeout <= 0 {
		cfg.RoundTimeout = DefaultConsensusConfig.RoundTimeout
	}

	return &ConsensusEngine{
		privKey:         privKey,
		address:         address,
		valSet:          valSet,
		executor:        executor,
		config:          cfg,
		view:            0,
		state:           StateNewRound,
		proposals:       make(map[uint64]*Proposal),
		votes:           make(map[uint64]map[VoteType]map[types.Address]*Vote),
		hasPrecommitted: make(map[uint64]bool),
	}
}

// View returns the current view/round of the consensus engine.
func (e *ConsensusEngine) View() uint64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.view
}

// GetProposal retrieves the proposal cached for the given view.
func (e *ConsensusEngine) GetProposal(view uint64) *Proposal {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.proposals[view]
}

// State returns the current round state.
func (e *ConsensusEngine) State() RoundState {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.state
}

// IsLeader checks if this node is the designated leader for the specified view.
func (e *ConsensusEngine) IsLeader(view uint64) bool {
	return e.valSet.GetLeader(view) == e.address
}

// CreateProposal allows the round leader to construct, sign, and broadcast a proposal.
func (e *ConsensusEngine) CreateProposal(view uint64, block *types.Block) (*Proposal, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.IsLeader(view) {
		return nil, fmt.Errorf("node %s is not the leader for view %d", e.address.Hex(), view)
	}

	proposal := &Proposal{
		View:     view,
		Block:    block,
		Proposer: e.address,
	}

	if err := proposal.Sign(e.privKey); err != nil {
		return nil, fmt.Errorf("failed to sign proposal: %w", err)
	}

	e.proposals[view] = proposal
	e.state = StatePropose
	return proposal, nil
}

// OnProposal validates an incoming block proposal and produces a PREVOTE.
func (e *ConsensusEngine) OnProposal(p *Proposal) (*Vote, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if p == nil || p.Block == nil {
		return nil, errors.New("proposal or block is nil")
	}

	// 1. Verify leader authorization for view
	expectedLeader := e.valSet.GetLeader(p.View)
	if p.Proposer != expectedLeader {
		return nil, fmt.Errorf("invalid proposer: expected %s, got %s", expectedLeader.Hex(), p.Proposer.Hex())
	}

	// 2. Verify cryptographic signature of the proposal
	if !p.VerifySignature() {
		return nil, errors.New("proposal signature verification failed")
	}

	// 3. Detect Equivocation (conflicting proposals for the same view)
	if existing, exists := e.proposals[p.View]; exists && existing.Block.Hash() != p.Block.Hash() {
		return nil, fmt.Errorf("equivocation detected for view %d: received conflicting proposal from leader %s", p.View, p.Proposer.Hex())
	}

	e.proposals[p.View] = p
	e.state = StatePrevote

	vote := &Vote{
		View:      p.View,
		Type:      VotePrevote,
		Validator: e.address,
	}

	// 3. Local execution and StateRoot verification
	if e.executor != nil {
		computedStateRoot, err := e.executor.VerifyAndExecute(p.Block)
		if err != nil || computedStateRoot != p.Block.Header.StateRoot {
			// Proposal invalid: vote nil (ZeroHash)
			vote.BlockHash = types.ZeroHash
			_ = vote.Sign(e.privKey)
			return vote, fmt.Errorf("block verification failed: computed root %s != header root %s (err: %v)",
				computedStateRoot.Hex(), p.Block.Header.StateRoot.Hex(), err)
		}
	}

	// Block is valid: cast positive PREVOTE
	vote.BlockHash = p.Block.Hash()
	if err := vote.Sign(e.privKey); err != nil {
		return nil, fmt.Errorf("failed to sign prevote: %w", err)
	}

	return vote, nil
}

// OnVote processes incoming PREVOTE and PRECOMMIT messages and advances consensus stages.
// Returns a PRECOMMIT vote if a 2/3+ Polka was reached, or a CommitCertificate if finality is achieved.
func (e *ConsensusEngine) OnVote(v *Vote) (*Vote, *CommitCertificate, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if v == nil {
		return nil, nil, errors.New("cannot process nil vote")
	}

	// 1. Verify validator authorization in committee
	if !e.valSet.HasAddress(v.Validator) {
		return nil, nil, fmt.Errorf("validator %s not in active validator set", v.Validator.Hex())
	}

	// 2. Verify cryptographic signature of the vote
	if !v.VerifySignature() {
		return nil, nil, fmt.Errorf("invalid signature on %s from %s", v.Type, v.Validator.Hex())
	}

	// Initialize nested vote caches
	if e.votes[v.View] == nil {
		e.votes[v.View] = make(map[VoteType]map[types.Address]*Vote)
	}
	if e.votes[v.View][v.Type] == nil {
		e.votes[v.View][v.Type] = make(map[types.Address]*Vote)
	}

	// Record vote (ignore duplicate)
	e.votes[v.View][v.Type][v.Validator] = v

	// Tally voting power for this vote type across all candidates in this view
	tally := make(map[types.Hash]uint64)
	var voteList []*Vote
	for _, vote := range e.votes[v.View][v.Type] {
		voteList = append(voteList, vote)
		power := e.valSet.GetVotingPower(vote.Validator)
		tally[vote.BlockHash] += power
	}

	quorum := e.valSet.QuorumPower()

	// 3. Process PREVOTE -> Check for 2/3+ Polka to emit PRECOMMIT
	if v.Type == VotePrevote && !e.hasPrecommitted[v.View] {
		for blockHash, totalPower := range tally {
			if totalPower >= quorum {
				e.hasPrecommitted[v.View] = true
				e.state = StatePrecommit

				precommitVote := &Vote{
					View:      v.View,
					BlockHash: blockHash,
					Type:      VotePrecommit,
					Validator: e.address,
				}

				if !blockHash.IsZero() && e.proposals[v.View] != nil {
					// Lock onto this block for BFT safety
					e.lockedBlock = e.proposals[v.View].Block
					e.lockedView = v.View
				}

				if err := precommitVote.Sign(e.privKey); err != nil {
					return nil, nil, fmt.Errorf("failed to sign precommit: %w", err)
				}
				return precommitVote, nil, nil
			}
		}
	}

	// 4. Process PRECOMMIT -> Check for 2/3+ Supermajority to finalize block
	if v.Type == VotePrecommit {
		for blockHash, totalPower := range tally {
			if !blockHash.IsZero() && totalPower >= quorum {
				e.state = StateCommit

				var precommits []*Vote
				for _, vote := range voteList {
					if vote.BlockHash == blockHash {
						precommits = append(precommits, vote)
					}
				}

				cert := &CommitCertificate{
					View:       v.View,
					BlockHash:  blockHash,
					Precommits: precommits,
					TotalPower: totalPower,
				}
				e.committedCert = cert
				return nil, cert, nil
			}
		}
	}

	return nil, nil, nil
}

// AdvanceView moves the engine to view+1 and resets stage caches.
func (e *ConsensusEngine) AdvanceView(newView uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.view = newView
	e.state = StateNewRound
	e.hasPrecommitted[newView] = false
	e.committedCert = nil
}
