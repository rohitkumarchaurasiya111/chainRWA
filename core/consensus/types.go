package consensus

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/crypto"

	"chainRWA/core/types"
)

// VoteType distinguishes the two voting stages in BFT consensus.
type VoteType byte

const (
	VotePrevote   VoteType = 0x01
	VotePrecommit VoteType = 0x02
)

func (vt VoteType) String() string {
	switch vt {
	case VotePrevote:
		return "PREVOTE"
	case VotePrecommit:
		return "PRECOMMIT"
	default:
		return "UNKNOWN"
	}
}

// Validator represents an authorized member of the BFT consensus committee.
type Validator struct {
	Address     types.Address `json:"address"`
	VotingPower uint64        `json:"votingPower"`
}

// ValidatorSet maintains the committee list and calculates supermajority quorum thresholds.
type ValidatorSet struct {
	Validators []*Validator `json:"validators"`
	TotalPower uint64       `json:"totalPower"`
}

// NewValidatorSet constructs a ValidatorSet and computes total voting power.
func NewValidatorSet(validators []*Validator) *ValidatorSet {
	var total uint64
	for _, v := range validators {
		total += v.VotingPower
	}
	return &ValidatorSet{
		Validators: validators,
		TotalPower: total,
	}
}

// QuorumPower calculates the Byzantine 2/3+ supermajority threshold: Q = floor(2*N/3) + 1.
func (vs *ValidatorSet) QuorumPower() uint64 {
	return (vs.TotalPower * 2 / 3) + 1
}

// HasAddress returns true if addr is a registered validator.
func (vs *ValidatorSet) HasAddress(addr types.Address) bool {
	for _, v := range vs.Validators {
		if v.Address == addr {
			return true
		}
	}
	return false
}

// GetVotingPower returns the voting power of an address (0 if not in set).
func (vs *ValidatorSet) GetVotingPower(addr types.Address) uint64 {
	for _, v := range vs.Validators {
		if v.Address == addr {
			return v.VotingPower
		}
	}
	return 0
}

// GetLeader returns the deterministic round-robin leader for a given view/round.
func (vs *ValidatorSet) GetLeader(view uint64) types.Address {
	if len(vs.Validators) == 0 {
		return types.ZeroAddress
	}
	idx := view % uint64(len(vs.Validators))
	return vs.Validators[idx].Address
}

// Vote represents a cryptographically signed vote by a validator for a specific block hash.
type Vote struct {
	View      uint64        `json:"view"`
	BlockHash types.Hash    `json:"blockHash"` // ZeroHash indicates a nil vote (e.g. invalid proposal)
	Type      VoteType      `json:"type"`
	Validator types.Address `json:"validator"`
	Signature []byte        `json:"signature"` // 65-byte secp256k1 signature
}

// SigningHash produces the canonical 32-byte hash over Vote fields excluding Signature.
func (v *Vote) SigningHash() types.Hash {
	buf := new(bytes.Buffer)

	var viewBytes [8]byte
	binary.BigEndian.PutUint64(viewBytes[:], v.View)
	buf.Write(viewBytes[:])

	buf.Write(v.BlockHash[:])
	buf.WriteByte(byte(v.Type))
	buf.Write(v.Validator[:])

	return sha256.Sum256(buf.Bytes())
}

// Sign signs the vote using the validator's private key.
func (v *Vote) Sign(prv *ecdsa.PrivateKey) error {
	if prv == nil {
		return errors.New("private key is nil")
	}
	h := v.SigningHash()
	sig, err := crypto.Sign(h[:], prv)
	if err != nil {
		return fmt.Errorf("failed to sign vote: %w", err)
	}
	v.Signature = sig
	return nil
}

// VerifySignature verifies that the vote was signed by v.Validator.
func (v *Vote) VerifySignature() bool {
	if len(v.Signature) != 65 {
		return false
	}
	h := v.SigningHash()
	pubKeyBytes, err := crypto.Ecrecover(h[:], v.Signature)
	if err != nil {
		return false
	}
	pubKey, err := crypto.UnmarshalPubkey(pubKeyBytes)
	if err != nil {
		return false
	}
	recovered := types.Address(crypto.PubkeyToAddress(*pubKey))
	return recovered == v.Validator
}

// Proposal represents a block proposed by the designated round leader.
type Proposal struct {
	View      uint64        `json:"view"`
	Block     *types.Block  `json:"block"`
	Proposer  types.Address `json:"proposer"`
	Signature []byte        `json:"signature"` // 65-byte secp256k1 signature
}

// SigningHash produces the canonical 32-byte digest of the proposal header.
func (p *Proposal) SigningHash() types.Hash {
	buf := new(bytes.Buffer)

	var viewBytes [8]byte
	binary.BigEndian.PutUint64(viewBytes[:], p.View)
	buf.Write(viewBytes[:])

	var blkHash types.Hash
	if p.Block != nil {
		blkHash = p.Block.Hash()
	}
	buf.Write(blkHash[:])
	buf.Write(p.Proposer[:])

	return sha256.Sum256(buf.Bytes())
}

// Sign signs the proposal using the leader's private key.
func (p *Proposal) Sign(prv *ecdsa.PrivateKey) error {
	if prv == nil {
		return errors.New("private key is nil")
	}
	h := p.SigningHash()
	sig, err := crypto.Sign(h[:], prv)
	if err != nil {
		return fmt.Errorf("failed to sign proposal: %w", err)
	}
	p.Signature = sig
	return nil
}

// VerifySignature verifies that the proposal was signed by p.Proposer.
func (p *Proposal) VerifySignature() bool {
	if len(p.Signature) != 65 {
		return false
	}
	h := p.SigningHash()
	pubKeyBytes, err := crypto.Ecrecover(h[:], p.Signature)
	if err != nil {
		return false
	}
	pubKey, err := crypto.UnmarshalPubkey(pubKeyBytes)
	if err != nil {
		return false
	}
	recovered := types.Address(crypto.PubkeyToAddress(*pubKey))
	return recovered == p.Proposer
}

// CommitCertificate aggregates a supermajority quorum (>2/3) of precommit votes finalizing a block.
type CommitCertificate struct {
	View       uint64        `json:"view"`
	BlockHash  types.Hash    `json:"blockHash"`
	Precommits []*Vote       `json:"precommits"`
	TotalPower uint64        `json:"totalPower"`
}
