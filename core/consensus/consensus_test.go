package consensus_test

import (
	"crypto/ecdsa"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/core/consensus"
	"chainRWA/core/types"
)

type mockExecutor struct {
	expectedStateRoot types.Hash
	shouldFail        bool
}

func (m *mockExecutor) VerifyAndExecute(block *types.Block) (types.Hash, error) {
	if m.shouldFail {
		return types.ZeroHash, types.ZeroAddress.Validate()
	}
	return m.expectedStateRoot, nil
}

func setup4ValidatorCommittee(t *testing.T) ([]*ecdsa.PrivateKey, []types.Address, *consensus.ValidatorSet) {
	keys := make([]*ecdsa.PrivateKey, 4)
	addrs := make([]types.Address, 4)
	valList := make([]*consensus.Validator, 4)

	for i := 0; i < 4; i++ {
		k, err := crypto.GenerateKey()
		if err != nil {
			t.Fatalf("failed to generate key: %v", err)
		}
		keys[i] = k
		addr := types.Address(crypto.PubkeyToAddress(k.PublicKey))
		addrs[i] = addr
		valList[i] = &consensus.Validator{
			Address:     addr,
			VotingPower: 1,
		}
	}

	valSet := consensus.NewValidatorSet(valList)
	return keys, addrs, valSet
}

func TestValidatorSetQuorum(t *testing.T) {
	_, _, valSet := setup4ValidatorCommittee(t)

	if valSet.TotalPower != 4 {
		t.Fatalf("expected total power 4, got %d", valSet.TotalPower)
	}

	// For n=4, 2/3 threshold is: (4*2/3) + 1 = 2 + 1 = 3
	if valSet.QuorumPower() != 3 {
		t.Fatalf("expected quorum power 3, got %d", valSet.QuorumPower())
	}

	// Test leader round robin
	leader0 := valSet.GetLeader(0)
	leader1 := valSet.GetLeader(1)
	leader4 := valSet.GetLeader(4)

	if leader0 != valSet.Validators[0].Address {
		t.Fatalf("expected leader 0 to be validator 0")
	}
	if leader1 != valSet.Validators[1].Address {
		t.Fatalf("expected leader 1 to be validator 1")
	}
	if leader4 != leader0 {
		t.Fatalf("expected view 4 to wrap around to leader 0")
	}
}

func TestVoteAndProposalSignatures(t *testing.T) {
	keys, addrs, _ := setup4ValidatorCommittee(t)

	// Test Vote
	vote := &consensus.Vote{
		View:      1,
		BlockHash: types.BytesToHash([]byte("block_hash_test")),
		Type:      consensus.VotePrevote,
		Validator: addrs[0],
	}

	if err := vote.Sign(keys[0]); err != nil {
		t.Fatalf("failed to sign vote: %v", err)
	}
	if !vote.VerifySignature() {
		t.Fatalf("vote signature verification failed")
	}

	// Tamper with vote
	vote.View = 2
	if vote.VerifySignature() {
		t.Fatalf("tampered vote should fail signature verification")
	}

	// Test Proposal
	blk := types.NewBlock(types.ZeroHash, 1, 1700000000, types.ZeroHash, nil)
	prop := &consensus.Proposal{
		View:     1,
		Block:    blk,
		Proposer: addrs[0],
	}
	if err := prop.Sign(keys[0]); err != nil {
		t.Fatalf("failed to sign proposal: %v", err)
	}
	if !prop.VerifySignature() {
		t.Fatalf("proposal signature verification failed")
	}
}

func TestFullBFTConsensusRound(t *testing.T) {
	keys, addrs, valSet := setup4ValidatorCommittee(t)

	mockStateRoot := types.BytesToHash([]byte("mock_valid_state_root"))
	executor := &mockExecutor{expectedStateRoot: mockStateRoot}

	// Create 4 consensus engines for the 4 validators
	engines := make([]*consensus.ConsensusEngine, 4)
	for i := 0; i < 4; i++ {
		engines[i] = consensus.NewConsensusEngine(keys[i], addrs[i], valSet, executor, consensus.DefaultConsensusConfig)
	}

	// View 0 Leader is Node 0
	leaderIdx := 0
	blockHeader := &types.Header{
		ParentHash: types.ZeroHash,
		Number:     1,
		Timestamp:  1700000000,
		StateRoot:  mockStateRoot,
	}
	candidateBlock := &types.Block{Header: blockHeader, Transactions: nil}

	// 1. Leader proposes block
	proposal, err := engines[leaderIdx].CreateProposal(0, candidateBlock)
	if err != nil {
		t.Fatalf("failed to create proposal: %v", err)
	}

	// 2. All 4 nodes receive proposal and cast PREVOTES
	prevotes := make([]*consensus.Vote, 4)
	for i := 0; i < 4; i++ {
		pv, err := engines[i].OnProposal(proposal)
		if err != nil {
			t.Fatalf("node %d failed OnProposal: %v", i, err)
		}
		if pv.BlockHash.IsZero() {
			t.Fatalf("node %d voted nil unexpectedly", i)
		}
		prevotes[i] = pv
	}

	// 3. Gossip PREVOTES: deliver all prevotes to each node to reach Polka (>2/3) and generate PRECOMMITS
	precommits := make([]*consensus.Vote, 4)
	for i := 0; i < 4; i++ {
		for _, pv := range prevotes {
			pc, _, err := engines[i].OnVote(pv)
			if err != nil {
				t.Fatalf("error processing prevote on node %d: %v", i, err)
			}
			if pc != nil {
				precommits[i] = pc
			}
		}
		if precommits[i] == nil {
			t.Fatalf("node %d failed to generate precommit after 4 prevotes", i)
		}
	}

	// 4. Gossip PRECOMMITS: deliver all precommits to each node to finalize block (>2/3)
	for i := 0; i < 4; i++ {
		var finalCert *consensus.CommitCertificate
		for _, pc := range precommits {
			_, cert, err := engines[i].OnVote(pc)
			if err != nil {
				t.Fatalf("error processing precommit on node %d: %v", i, err)
			}
			if cert != nil {
				finalCert = cert
			}
		}

		if finalCert == nil {
			t.Fatalf("node %d failed to finalize block", i)
		}
		if finalCert.BlockHash != candidateBlock.Hash() {
			t.Fatalf("node %d commit certificate hash mismatch", i)
		}
		if len(finalCert.Precommits) < int(valSet.QuorumPower()) {
			t.Fatalf("commit certificate has insufficient signatures: %d", len(finalCert.Precommits))
		}
		if engines[i].State() != consensus.StateCommit {
			t.Fatalf("node %d did not reach StateCommit", i)
		}
	}
}

func TestByzantineToleranceOneNodeOffline(t *testing.T) {
	keys, addrs, valSet := setup4ValidatorCommittee(t)
	mockStateRoot := types.BytesToHash([]byte("mock_valid_state_root"))
	executor := &mockExecutor{expectedStateRoot: mockStateRoot}

	// 4 nodes in committee, but Node 3 is OFFLINE
	engines := make([]*consensus.ConsensusEngine, 3)
	for i := 0; i < 3; i++ {
		engines[i] = consensus.NewConsensusEngine(keys[i], addrs[i], valSet, executor, consensus.DefaultConsensusConfig)
	}

	blockHeader := &types.Header{
		ParentHash: types.ZeroHash,
		Number:     1,
		Timestamp:  1700000000,
		StateRoot:  mockStateRoot,
	}
	candidateBlock := &types.Block{Header: blockHeader, Transactions: nil}

	// Leader (Node 0) proposes
	proposal, err := engines[0].CreateProposal(0, candidateBlock)
	if err != nil {
		t.Fatalf("create proposal failed: %v", err)
	}

	// Only 3 online nodes prevote
	prevotes := make([]*consensus.Vote, 3)
	for i := 0; i < 3; i++ {
		pv, err := engines[i].OnProposal(proposal)
		if err != nil {
			t.Fatalf("on proposal error: %v", err)
		}
		prevotes[i] = pv
	}

	// Gossip prevotes among the 3 nodes: 3/4 is quorum!
	precommits := make([]*consensus.Vote, 3)
	for i := 0; i < 3; i++ {
		for _, pv := range prevotes {
			pc, _, _ := engines[i].OnVote(pv)
			if pc != nil {
				precommits[i] = pc
			}
		}
		if precommits[i] == nil {
			t.Fatalf("node %d failed to precommit with 3/4 prevotes", i)
		}
	}

	// Gossip precommits among the 3 nodes: 3/4 precommits finalize!
	for i := 0; i < 3; i++ {
		var cert *consensus.CommitCertificate
		for _, pc := range precommits {
			_, c, _ := engines[i].OnVote(pc)
			if c != nil {
				cert = c
			}
		}
		if cert == nil {
			t.Fatalf("node %d failed to finalize block with 1 validator offline (f=1)", i)
		}
		if cert.TotalPower < 3 {
			t.Fatalf("expected at least 3 votes in certificate, got %d", cert.TotalPower)
		}
	}
}

func TestByzantineInvalidStateRootRejection(t *testing.T) {
	keys, addrs, valSet := setup4ValidatorCommittee(t)

	// Executor expects valid state root "good_root"
	executor := &mockExecutor{expectedStateRoot: types.BytesToHash([]byte("good_root"))}
	node := consensus.NewConsensusEngine(keys[1], addrs[1], valSet, executor, consensus.DefaultConsensusConfig)

	// Proposer maliciously puts "bad_root" into block header
	badHeader := &types.Header{
		ParentHash: types.ZeroHash,
		Number:     1,
		Timestamp:  1700000000,
		StateRoot:  types.BytesToHash([]byte("bad_root")), // Fraudulent StateRoot!
	}
	badBlock := &types.Block{Header: badHeader, Transactions: nil}

	prop := &consensus.Proposal{
		View:     0,
		Block:    badBlock,
		Proposer: addrs[0],
	}
	_ = prop.Sign(keys[0])

	vote, err := node.OnProposal(prop)
	if err == nil {
		t.Fatalf("expected error on proposal with invalid state root")
	}

	// Node must vote nil (ZeroHash) to reject the block
	if !vote.BlockHash.IsZero() {
		t.Fatalf("expected node to vote nil (ZeroHash), got %s", vote.BlockHash.Hex())
	}
}
