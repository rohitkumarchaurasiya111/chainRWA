package consensus_test

import (
	"crypto/ecdsa"
	"fmt"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"chainRWA/core/consensus"
	"chainRWA/core/types"
)

type faultMockExecutor struct {
	validStateRoot types.Hash
	tamperRoot     bool
}

func (m *faultMockExecutor) VerifyAndExecute(block *types.Block) (types.Hash, error) {
	if m.tamperRoot {
		return types.ZeroHash, fmt.Errorf("state transition execution failed: invalid state proof")
	}
	return m.validStateRoot, nil
}

func setup4NodeCluster(t *testing.T, expectedRoot types.Hash) ([]*ecdsa.PrivateKey, []types.Address, *consensus.ValidatorSet, []*consensus.ConsensusEngine, []*faultMockExecutor) {
	keys := make([]*ecdsa.PrivateKey, 4)
	addrs := make([]types.Address, 4)
	valList := make([]*consensus.Validator, 4)

	for i := 0; i < 4; i++ {
		k, err := crypto.GenerateKey()
		require.NoError(t, err)
		keys[i] = k
		addr := types.Address(crypto.PubkeyToAddress(k.PublicKey))
		addrs[i] = addr
		valList[i] = &consensus.Validator{
			Address:     addr,
			VotingPower: 1,
		}
	}

	valSet := consensus.NewValidatorSet(valList)
	engines := make([]*consensus.ConsensusEngine, 4)
	executors := make([]*faultMockExecutor, 4)

	for i := 0; i < 4; i++ {
		exec := &faultMockExecutor{validStateRoot: expectedRoot}
		executors[i] = exec
		cfg := consensus.ConsensusConfig{RoundTimeout: 50 * time.Millisecond}
		engines[i] = consensus.NewConsensusEngine(keys[i], addrs[i], valSet, exec, cfg)
	}

	return keys, addrs, valSet, engines, executors
}

// 1. Equivocation (Double Signing) Attack
// A Byzantine leader generates and signs two conflicting proposals for the same view.
// Assert that honest validators detect the equivocation, reject the second proposal, and
// advance to the next view where an honest leader commits a single valid block.
func TestEquivocationDoubleSigning(t *testing.T) {
	expectedRoot := types.BytesToHash([]byte("state_root_100"))
	keys, addrs, valSet, engines, _ := setup4NodeCluster(t, expectedRoot)

	view := uint64(0)
	leaderAddr := valSet.GetLeader(view)
	require.True(t, engines[0].IsLeader(view), "Node 0 should be leader for view 0")

	// Construct Block A
	blockA := types.NewBlock(types.ZeroHash, 1, 1700000001, expectedRoot, nil)

	// Construct Conflicting Block B for the same height/view (different timestamp)
	blockB := types.NewBlock(types.ZeroHash, 1, 1700000002, expectedRoot, nil)
	require.NotEqual(t, blockA.Hash(), blockB.Hash(), "Block A and B must have distinct hashes")

	// Malicious Leader 0 signs Proposal A
	propA, err := engines[0].CreateProposal(view, blockA)
	require.NoError(t, err)

	// Honest Validator 1 receives Proposal A first
	voteA, err := engines[1].OnProposal(propA)
	require.NoError(t, err)
	require.NotNil(t, voteA)
	require.Equal(t, voteA.BlockHash, blockA.Hash(), "Validator 1 should prevote for Proposal A")

	// Byzantine Leader now double-signs Proposal B for view 0 and delivers to Validator 1
	propB := &consensus.Proposal{
		View:     view,
		Block:    blockB,
		Proposer: leaderAddr,
	}
	err = propB.Sign(keys[0])
	require.NoError(t, err)

	// Honest Validator 1 receives conflicting Proposal B
	voteB, err := engines[1].OnProposal(propB)
	require.Error(t, err, "Honest validator must detect equivocation and reject conflicting proposal")
	require.Contains(t, err.Error(), "equivocation detected")
	require.Nil(t, voteB, "Validator must not emit a vote for an equivocating proposal")

	// Timeout occurs: honest validators advance view to 1
	nextView := uint64(1)
	for i := 0; i < 4; i++ {
		engines[i].AdvanceView(nextView)
		require.Equal(t, nextView, engines[i].View())
	}

	// In view 1, Node 1 is the leader
	require.True(t, engines[1].IsLeader(nextView))
	blockC := types.NewBlock(types.ZeroHash, 1, 1700000003, expectedRoot, nil)
	propC, err := engines[1].CreateProposal(nextView, blockC)
	require.NoError(t, err)

	// All honest validators process Proposal C
	prevotes := make([]*consensus.Vote, 4)
	for i := 0; i < 4; i++ {
		v, err := engines[i].OnProposal(propC)
		require.NoError(t, err)
		prevotes[i] = v
	}

	// Exchange prevotes to reach 2/3+ Polka
	precommits := make([]*consensus.Vote, 4)
	for i := 0; i < 4; i++ {
		for j := 0; j < 3; j++ { // 3 votes meet quorum
			precommit, _, err := engines[i].OnVote(prevotes[j])
			require.NoError(t, err)
			if precommit != nil {
				precommits[i] = precommit
			}
		}
		require.NotNil(t, precommits[i], "Node %d should have emitted precommit", i)
	}

	// Exchange precommits to finalize Block C
	var finalCert *consensus.CommitCertificate
	for i := 0; i < 4; i++ {
		for j := 0; j < 3; j++ {
			_, cert, err := engines[i].OnVote(precommits[j])
			require.NoError(t, err)
			if cert != nil {
				finalCert = cert
			}
		}
	}

	require.NotNil(t, finalCert, "Supermajority reached; Block C finalized despite leader equivocation in view 0")
	require.Equal(t, blockC.Hash(), finalCert.BlockHash)
	_ = addrs
}

// 2. Liveness & Timeout Stall
// Leader for view 0 crashes or refuses to propose. Assert that round timers trigger,
// view increments, and the new leader in view 1 successfully achieves finality.
func TestLivenessTimeoutStall(t *testing.T) {
	expectedRoot := types.BytesToHash([]byte("state_root_200"))
	_, _, valSet, engines, _ := setup4NodeCluster(t, expectedRoot)

	view0 := uint64(0)
	require.True(t, engines[0].IsLeader(view0))

	// Node 0 is simulated as dead (silent) -> No proposal is generated for view 0.
	// Honest nodes 1, 2, 3 wait for round timeout
	for i := 1; i < 4; i++ {
		require.Equal(t, consensus.StateNewRound, engines[i].State())
	}

	// Round timeout expires -> Pacemaker advances view to 1
	view1 := uint64(1)
	for i := 0; i < 4; i++ {
		engines[i].AdvanceView(view1)
	}

	// Node 1 is the leader for view 1
	require.Equal(t, valSet.GetLeader(view1), valSet.Validators[1].Address)
	require.True(t, engines[1].IsLeader(view1))

	validBlock := types.NewBlock(types.ZeroHash, 1, 1700000010, expectedRoot, nil)
	prop1, err := engines[1].CreateProposal(view1, validBlock)
	require.NoError(t, err)

	// Honest nodes (1, 2, 3) process proposal
	prevotes := make([]*consensus.Vote, 4)
	for i := 1; i < 4; i++ {
		v, err := engines[i].OnProposal(prop1)
		require.NoError(t, err)
		prevotes[i] = v
	}

	// Process prevotes
	precommits := make([]*consensus.Vote, 4)
	for i := 1; i < 4; i++ {
		for j := 1; j < 4; j++ {
			pc, _, err := engines[i].OnVote(prevotes[j])
			require.NoError(t, err)
			if pc != nil {
				precommits[i] = pc
			}
		}
		require.NotNil(t, precommits[i])
	}

	// Finalize commit certificate
	var commitCert *consensus.CommitCertificate
	for i := 1; i < 4; i++ {
		for j := 1; j < 4; j++ {
			_, cert, err := engines[i].OnVote(precommits[j])
			require.NoError(t, err)
			if cert != nil {
				commitCert = cert
			}
		}
	}

	require.NotNil(t, commitCert)
	require.Equal(t, validBlock.Hash(), commitCert.BlockHash)
	require.Equal(t, view1, commitCert.View)
}

// 3. Invalid State Root Attack
// A Byzantine leader proposes a block with an artificially modified/forged StateRoot.
// Non-leader nodes re-execute transactions, detect the state root mismatch, cast nil prevotes,
// and refuse to precommit or commit the forged block.
func TestInvalidStateRootAttack(t *testing.T) {
	correctRoot := types.BytesToHash([]byte("real_computed_state_root"))
	_, _, _, engines, executors := setup4NodeCluster(t, correctRoot)

	// Ensure executors compute correctRoot
	for i := 0; i < 4; i++ {
		executors[i].validStateRoot = correctRoot
	}

	view := uint64(0)
	// Malicious leader crafts a block with a forged StateRoot
	forgedRoot := types.BytesToHash([]byte("TAMPERED_BYZANTINE_STATE_ROOT"))
	maliciousBlock := types.NewBlock(types.ZeroHash, 1, 1700000020, forgedRoot, nil)

	prop, err := engines[0].CreateProposal(view, maliciousBlock)
	require.NoError(t, err)

	// Honest validators (1, 2, 3) receive the proposal
	for i := 1; i < 4; i++ {
		vote, err := engines[i].OnProposal(prop)
		// OnProposal must return an error indicating state root mismatch
		require.Error(t, err)
		require.Contains(t, err.Error(), "block verification failed")
		require.NotNil(t, vote)
		// Must cast a nil vote (ZeroHash)
		require.True(t, vote.BlockHash.IsZero(), "Honest validator must cast a nil vote on tampered state root")
		require.Equal(t, consensus.VotePrevote, vote.Type)
	}

	// Ensure honest nodes never reach Polka or emit PRECOMMIT for the tampered block
	for i := 1; i < 4; i++ {
		require.Equal(t, consensus.StatePrevote, engines[i].State())
	}
}

// 4. Threshold Boundary: 2 Nodes Offline (f=2 in n=4)
// In a 4-node cluster with quorum Q=3, if 2 nodes are offline, only 2 nodes vote.
// Assert that no quorum is reached and the network safely halts without committing forks.
func TestThresholdBoundaryTwoNodesOffline(t *testing.T) {
	expectedRoot := types.BytesToHash([]byte("state_root_threshold"))
	_, _, _, engines, _ := setup4NodeCluster(t, expectedRoot)

	view := uint64(0)
	validBlock := types.NewBlock(types.ZeroHash, 1, 1700000030, expectedRoot, nil)

	// Node 0 proposes block
	prop, err := engines[0].CreateProposal(view, validBlock)
	require.NoError(t, err)

	// Only Node 0 and Node 1 are online (Nodes 2 and 3 are offline)
	vote0, err := engines[0].OnProposal(prop)
	require.NoError(t, err)
	vote1, err := engines[1].OnProposal(prop)
	require.NoError(t, err)

	// Nodes 0 and 1 exchange votes
	// Node 0 receives vote 0 and vote 1
	pc0, cert0, err := engines[0].OnVote(vote0)
	require.NoError(t, err)
	require.Nil(t, pc0)
	require.Nil(t, cert0)

	pc1, cert1, err := engines[0].OnVote(vote1)
	require.NoError(t, err)
	require.Nil(t, pc1, "Total voting power is 2 < Quorum (3); no precommit should be emitted")
	require.Nil(t, cert1)

	// State of Node 0 and Node 1 must remain in Prevote stage, never reaching Precommit or Commit
	require.Equal(t, consensus.StatePrevote, engines[0].State())
	require.Equal(t, consensus.StatePrevote, engines[1].State())
}
