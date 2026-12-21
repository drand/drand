//nolint:dupl,funlen,maintidx
package dkg

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/drand/drand/v2/common/key"
	"github.com/drand/drand/v2/crypto"
	"github.com/drand/drand/v2/internal/util"
	drand "github.com/drand/drand/v2/protobuf/dkg"
)

// alice, bob and carol are the actors for all the tests
// alice acts as the leader in tests where necessary
var alice = NewParticipant("alice")
var bob = NewParticipant("bob")
var carol = NewParticipant("carol")

func TestProposalValidation(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	current := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
	threeNodes := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
	tests := []struct {
		name     string
		state    *DBState
		terms    *drand.ProposalTerms
		expected error
	}{
		{
			name:  "valid proposal returns no error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Leader = current.Leader
				proposal.Remaining = []*drand.Participant{
					current.Leader,
					bob,
				}
				return proposal
			}(),
			expected: nil,
		},
		{
			name:  "timeout in the past returns error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Timeout = timestamppb.New(time.Now().Add(-10 * time.Hour))
				return proposal
			}(),
			expected: ErrTimeoutReached,
		},
		{
			name:     "non-matching beaconID returns error",
			state:    current,
			terms:    NewValidProposal("some other beacon ID", 2, alice, bob),
			expected: ErrInvalidBeaconID,
		},
		{
			name:  "epoch 0 returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Epoch = 0
				return proposal
			}(),
			expected: ErrInvalidEpoch,
		},
		{
			name:  "if epoch is 1, nodes remaining returns an error",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				proposal := NewInitialProposal(beaconID, alice, bob)
				proposal.Remaining = []*drand.Participant{
					NewParticipant("somebody.com"),
				}
				return proposal
			}(),
			expected: ErrOnlyJoinersAllowedForFirstEpoch,
		},
		{
			name:  "if epoch is 1, nodes leaving returns an error",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				proposal := NewInitialProposal(beaconID, alice, bob)
				proposal.Leaving = []*drand.Participant{
					NewParticipant("somebody.com"),
				}
				return proposal
			}(),
			expected: ErrOnlyJoinersAllowedForFirstEpoch,
		},
		{
			name:  "if epoch is 1, alice not joining returns an error",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				proposal := NewInitialProposal(beaconID, alice, bob)
				proposal.Joining = []*drand.Participant{
					NewParticipant("somebody.com"),
					bob,
				}
				return proposal
			}(),
			expected: ErrLeaderNotJoining,
		},
		{
			name:  "if epoch is > 1, no nodes remaining returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Epoch = 2
				proposal.Joining = []*drand.Participant{
					alice,
					bob,
				}
				proposal.Remaining = nil
				return proposal
			}(),
			expected: ErrNoNodesRemaining,
		},
		{
			name:  "if epoch is > 1, alice joining returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Epoch = 2
				proposal.Joining = []*drand.Participant{
					proposal.Leader,
				}
				proposal.Remaining = []*drand.Participant{bob}
				return proposal
			}(),
			expected: ErrLeaderCantJoinAfterFirstEpoch,
		},
		{
			name:  "if epoch is > 1, alice leaving returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Leaving = []*drand.Participant{
					proposal.Leader,
				}
				proposal.Remaining = []*drand.Participant{bob}
				proposal.Threshold = 1
				return proposal
			}(),
			expected: ErrLeaderNotRemaining,
		},
		{
			name:  "if epoch is > 1, alice not remaining returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				proposal.Remaining = []*drand.Participant{
					NewParticipant("somebody.com"),
					bob,
				}
				return proposal
			}(),
			expected: ErrLeaderNotRemaining,
		},
		{
			name:  "threshold higher than the number of remaining + joining nodes returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				invalidProposal := NewValidProposal(beaconID, 2, alice, bob)
				invalidProposal.Threshold = 2
				invalidProposal.Remaining = []*drand.Participant{}
				return invalidProposal
			}(),
			expected: ErrThresholdHigherThanNodeCount,
		},
		{
			name: "threshold too low returns an error",
			state: func() *DBState {
				state := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
				state.Threshold = 3
				return state
			}(),
			terms: func() *drand.ProposalTerms {
				invalidProposal := NewValidProposal(beaconID, 2, alice, bob)
				invalidProposal.Threshold = 1
				invalidProposal.Remaining = []*drand.Participant{alice, bob}
				invalidProposal.Leaving = []*drand.Participant{carol}
				return invalidProposal
			}(),
			expected: ErrThresholdTooLow,
		},
		{
			name: "threshold too low to recover secret returns error",
			state: func() *DBState {
				state := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
				state.Threshold = 2
				return state
			}(),
			terms: func() *drand.ProposalTerms {
				invalidProposal := NewValidProposal(beaconID, 2, alice, bob)
				invalidProposal.Threshold = 1
				invalidProposal.Remaining = []*drand.Participant{alice, bob}
				invalidProposal.Leaving = []*drand.Participant{carol}
				return invalidProposal
			}(),
			expected: ErrThresholdTooLow,
		},
		{
			name:  "participants remaining who weren't in the previous epoch returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				invalidProposal := NewValidProposal(beaconID, 2, alice, bob)
				invalidProposal.Remaining = []*drand.Participant{
					invalidProposal.Leader,
					NewParticipant("node-who-didnt-exist-last-time"),
				}
				return invalidProposal
			}(),
			expected: ErrRemainingAndLeavingNodesMustExistInCurrentEpoch,
		},
		{
			name:  "participants leaving who weren't in the previous epoch returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				invalidProposal := NewValidProposal(beaconID, 2, alice, bob)
				invalidProposal.Leaving = []*drand.Participant{
					NewParticipant("node-who-didnt-exist-last-time"),
				}
				return invalidProposal
			}(),
			expected: ErrRemainingAndLeavingNodesMustExistInCurrentEpoch,
		},
		{
			name: "if current status is Left, any higher epoch value is valid",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Left, alice, bob)
				details.Epoch = 2
				return details
			}(),
			terms: func() *drand.ProposalTerms {
				validProposal := NewValidProposal(beaconID, 5, current.Leader, bob)
				validProposal.Leader = current.Leader
				validProposal.Remaining = []*drand.Participant{
					current.Leader,
					bob,
				}
				return validProposal
			}(),
			expected: nil,
		},
		{
			name: "if current status is not Left, a proposed epoch of 1 higher than the previous epoch succeeds",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				details.Epoch = 2
				return details
			}(),
			terms: func() *drand.ProposalTerms {
				return NewValidProposal(beaconID, 3, alice, bob)
			}(),
			expected: nil,
		},
		{
			name: "if current status is not Left, a proposed epoch of > 1 higher returns an error",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				return details
			}(),
			terms: func() *drand.ProposalTerms {
				return NewValidProposal(beaconID, 3, alice, bob)
			}(),
			expected: ErrInvalidEpoch,
		},
		{
			name: "a state migrated from a group file accepts any higher epoch",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				details.Leader = &drand.Participant{Address: alice.Address, Key: alice.Key}
				return details
			}(),
			terms:    NewValidProposal(beaconID, 5, alice, bob),
			expected: nil,
		},
		{
			name: "a state migrated from a group file still rejects a roster that doesn't match its group",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
				details.Leader = &drand.Participant{Address: alice.Address, Key: alice.Key}
				return details
			}(),
			terms:    NewValidProposal(beaconID, 5, alice, carol),
			expected: ErrMissingNodesInProposal,
		},
		{
			name: "proposed epoch less than the current epoch returns an error",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				details.Epoch = 3
				return details
			}(),
			terms: func() *drand.ProposalTerms {
				return NewValidProposal(beaconID, 2, alice, bob)
			}(),
			expected: ErrInvalidEpoch,
		},
		{
			name: "proposed epoch equal to the current epoch returns an error",
			state: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Left, alice, bob)
				details.Epoch = 3
				return details
			}(),
			terms: func() *drand.ProposalTerms {
				return NewValidProposal(beaconID, 3, alice, bob)
			}(),
			expected: ErrInvalidEpoch,
		},
		{
			name:     "leaving out an existing node in a proposal returns an error",
			state:    NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol),
			terms:    NewValidProposal(beaconID, 2, alice, carol),
			expected: ErrMissingNodesInProposal,
		},
		{
			name:     "proposing a remainer who doesn't exist in the current epoch returns an error",
			state:    NewCompleteDKGEntry(t, beaconID, Complete, alice),
			terms:    NewValidProposal(beaconID, 2, alice, bob),
			expected: ErrRemainingAndLeavingNodesMustExistInCurrentEpoch,
		},
		{
			name:  "invalid schemes return an error",
			state: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.SchemeID = "something made up"
				return p
			}(),
			expected: ErrInvalidScheme,
		},
		{
			name:  "trying to change the genesis time after the first epoch returns an error",
			state: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Epoch = 2
				p.GenesisTime = timestamppb.New(time.Now())
				return p
			}(),
			expected: ErrGenesisTimeNotEqual,
		},
		{
			name:  "for the first epoch, genesis seed cannot be provided",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 1, alice, bob)
				p.GenesisSeed = []byte("deadbeef")
				return p
			}(),
			expected: ErrNoGenesisSeedForFirstEpoch,
		},
		{
			name:  "for non-fresh after first epoch, genesis seed must not change",
			state: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.GenesisSeed = []byte("something-random")
				return p
			}(),
			expected: ErrGenesisSeedCannotChange,
		},
		{
			name:  "for fresh joining after first epoch, genesis seed must be provided but can be anything",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.GenesisSeed = []byte("something-random")
				return p
			}(),
			expected: nil,
		},
		{
			name:  "a node repeated in remaining returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Remaining = append(p.Remaining, bob)
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a node both remaining and leaving returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{bob}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a node both joining and remaining returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Joining = []*drand.Participant{bob}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a joiner using the address of a remainer returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Joining = []*drand.Participant{withAddressOf(carol, alice)}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a joiner using the key of a remainer returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Joining = []*drand.Participant{withAddressOf(bob, carol)}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "duplicate joiners in the first epoch return an error",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				p := NewInitialProposal(beaconID, alice, bob)
				p.Joining = append(p.Joining, bob)
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a node repeated in leaving returns an error",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{carol, carol}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a leaver using the address of a remainer returns an error",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{carol, withAddressOf(NewParticipant("dave"), bob)}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a node leaving and joining at the same address with a new key is valid",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{carol}
				p.Joining = []*drand.Participant{withAddressOf(NewParticipant("dave"), carol)}
				return p
			}(),
			expected: nil,
		},
		{
			name:  "a node leaving and joining with the same key at a new address returns an error",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{carol}
				p.Joining = []*drand.Participant{withAddressOf(carol, NewParticipant("dave"))}
				return p
			}(),
			expected: ErrJoinerKeyInCurrentEpoch,
		},
		{
			name:  "a node leaving and joining unchanged returns an error",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{carol}
				p.Joining = []*drand.Participant{carol}
				return p
			}(),
			expected: ErrDuplicateParticipant,
		},
		{
			name:  "a leaver using the key of a remainer is valid",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{withAddressOf(bob, carol)}
				return p
			}(),
			expected: nil,
		},
		{
			name:  "a leaver without key is valid",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{{Address: carol.Address}}
				return p
			}(),
			expected: nil,
		},
		{
			name:  "a leaver without address returns an error",
			state: threeNodes,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{{Key: carol.Key, Signature: carol.Signature}}
				return p
			}(),
			expected: ErrEmptyParticipant,
		},
		{
			name:  "a remainer without key returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice)
				p.Remaining = append(p.Remaining, &drand.Participant{Address: bob.Address})
				return p
			}(),
			expected: ErrEmptyParticipant,
		},
		{
			name:  "a nil participant returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{nil}
				return p
			}(),
			expected: ErrEmptyParticipant,
		},
		{
			name:  "a joiner without address returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Joining = []*drand.Participant{{Key: carol.Key, Signature: carol.Signature}}
				return p
			}(),
			expected: ErrEmptyParticipant,
		},
		{
			name:  "a joiner without key returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Joining = []*drand.Participant{{Address: carol.Address, Signature: carol.Signature}}
				return p
			}(),
			expected: ErrEmptyParticipant,
		},
		{
			name:  "more participants than the maximum returns an error",
			state: NewFreshState(beaconID),
			terms: func() *drand.ProposalTerms {
				p := NewInitialProposal(beaconID, alice)
				p.Joining = make([]*drand.Participant, MaxParticipants+1)
				for i := range p.Joining {
					p.Joining[i] = alice
				}
				return p
			}(),
			expected: ErrTooManyParticipants,
		},
		{
			name:  "a remainer with another key than in the previous epoch returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice)
				p.Remaining = append(p.Remaining, withAddressOf(carol, bob))
				return p
			}(),
			expected: ErrRemainingKeyMismatch,
		},
		{
			name:  "a leaver with another key than in the previous epoch is valid",
			state: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{withAddressOf(NewParticipant("dave"), carol)}
				return p
			}(),
			expected: nil,
		},
		{
			name:  "a leaver missing from the previous epoch returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{carol}
				return p
			}(),
			expected: ErrRemainingAndLeavingNodesMustExistInCurrentEpoch,
		},
		{
			name:  "a leaver with the key of a node of the previous epoch under another address returns an error",
			state: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol),
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leaving = []*drand.Participant{withAddressOf(carol, NewParticipant("dave"))}
				return p
			}(),
			expected: ErrRemainingAndLeavingNodesMustExistInCurrentEpoch,
		},
		{
			name:     "a leader with another key than in the previous epoch returns an error",
			state:    current,
			terms:    NewValidProposal(beaconID, 2, withAddressOf(carol, alice), bob),
			expected: ErrRemainingKeyMismatch,
		},
		{
			name:  "a leader differing from its remaining entry returns an error",
			state: current,
			terms: func() *drand.ProposalTerms {
				p := NewValidProposal(beaconID, 2, alice, bob)
				p.Leader = withAddressOf(carol, alice)
				return p
			}(),
			expected: ErrLeaderNotRemaining,
		},
		{
			name: "signatures differing from the previous group are valid",
			state: func() *DBState {
				// groups migrated from v1 do not hold the v2 signatures
				state := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				for _, node := range state.FinalGroup.Nodes {
					node.Signature = []byte("v1 signature")
				}
				return state
			}(),
			terms:    NewValidProposal(beaconID, 2, alice, bob),
			expected: nil,
		},
		{
			name: "a non-fresh state without a group returns an error",
			state: func() *DBState {
				state := NewCompleteDKGEntry(t, beaconID, Left, alice, bob)
				state.FinalGroup = nil
				return state
			}(),
			terms:    NewValidProposal(beaconID, 2, alice, bob),
			expected: ErrMissingPreviousGroup,
		},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result := ValidateProposal(test.state, test.terms)
			require.True(t, errors.Is(result, test.expected), "expected %s, got %s", test.expected, result)
		})
	}
}

//nolint:funlen
func TestProposalValidationChecksJoinerSignaturesLast(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	current := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
	fresh := NewFreshState(beaconID)
	// joiners whose signature does not verify
	badAlice := withSignatureOf(alice, bob)
	badCarol := withSignatureOf(carol, alice)
	badDave := withSignatureOf(NewParticipant("dave"), alice)
	// reshare returns a proposal for epoch 2 where alice and bob remain and badCarol joins
	reshare := func(change func(p *drand.ProposalTerms)) *drand.ProposalTerms {
		p := NewValidProposal(beaconID, 2, alice, bob)
		p.Joining = []*drand.Participant{badCarol}
		if change != nil {
			change(p)
		}
		return p
	}
	// initial returns a proposal for epoch 1 led by badAlice, with badCarol
	initial := func(change func(p *drand.ProposalTerms)) *drand.ProposalTerms {
		p := NewInitialProposal(beaconID, badAlice, badCarol)
		if change != nil {
			change(p)
		}
		return p
	}

	tests := []struct {
		name     string
		state    *DBState
		terms    *drand.ProposalTerms
		expected error
	}{
		{
			name:     "reshare for a remainer, valid otherwise",
			state:    current,
			terms:    reshare(nil),
			expected: key.ErrInvalidKeyScheme,
		},
		{
			name:     "reshare for a fresh joiner, valid otherwise",
			state:    fresh,
			terms:    reshare(nil),
			expected: key.ErrInvalidKeyScheme,
		},
		{
			name:     "first epoch, valid otherwise",
			state:    fresh,
			terms:    initial(nil),
			expected: key.ErrInvalidKeyScheme,
		},
		{
			name:     "invalid scheme",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.SchemeID = "nope" }),
			expected: ErrInvalidScheme,
		},
		{
			name:     "repeated joiner",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Joining = append(p.Joining, badCarol) }),
			expected: ErrDuplicateParticipant,
		},
		{
			name:     "timeout reached",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Timeout = timestamppb.New(time.Now().Add(-time.Minute)) }),
			expected: ErrTimeoutReached,
		},
		{
			name:     "threshold higher than the node count",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Threshold = 4 }),
			expected: ErrThresholdHigherThanNodeCount,
		},
		{
			name:     "threshold too low",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Threshold = 1 }),
			expected: ErrThresholdTooLow,
		},
		{
			name:     "first epoch proposed to a node with a finished DKG",
			state:    current,
			terms:    initial(nil),
			expected: ErrInvalidEpoch,
		},
		{
			name:     "skipped epoch",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Epoch = 3 }),
			expected: ErrInvalidEpoch,
		},
		{
			name:     "first epoch with a genesis seed",
			state:    fresh,
			terms:    initial(func(p *drand.ProposalTerms) { p.GenesisSeed = []byte("deadbeef") }),
			expected: ErrNoGenesisSeedForFirstEpoch,
		},
		{
			name:     "first epoch with a remainer",
			state:    fresh,
			terms:    initial(func(p *drand.ProposalTerms) { p.Remaining = []*drand.Participant{bob} }),
			expected: ErrOnlyJoinersAllowedForFirstEpoch,
		},
		{
			name:     "first epoch without the leader joining",
			state:    fresh,
			terms:    initial(func(p *drand.ProposalTerms) { p.Joining = []*drand.Participant{badCarol, badDave} }),
			expected: ErrLeaderNotJoining,
		},
		{
			name:  "reshare without remainers",
			state: current,
			terms: reshare(func(p *drand.ProposalTerms) {
				p.Remaining = nil
				p.Joining = append(p.Joining, badDave)
			}),
			expected: ErrNoNodesRemaining,
		},
		{
			name:     "reshare for a remainer led by a joiner",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Leader = badCarol }),
			expected: ErrLeaderCantJoinAfterFirstEpoch,
		},
		{
			name:     "reshare for a fresh joiner led by a joiner",
			state:    fresh,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Leader = badCarol }),
			expected: ErrLeaderCantJoinAfterFirstEpoch,
		},
		{
			name:     "reshare led by a node that does not remain",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Leader = badDave }),
			expected: ErrLeaderNotRemaining,
		},
		{
			name:     "reshare with less remainers than the previous threshold",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Remaining = []*drand.Participant{alice} }),
			expected: ErrNodeCountTooLow,
		},
		{
			name:     "reshare with another genesis time",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.GenesisTime = timestamppb.New(time.Unix(1, 0)) }),
			expected: ErrGenesisTimeNotEqual,
		},
		{
			name:     "reshare with another genesis seed",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.GenesisSeed = []byte("cafebabe") }),
			expected: ErrGenesisSeedCannotChange,
		},
		{
			name:     "reshare with another key for a remainer",
			state:    current,
			terms:    reshare(func(p *drand.ProposalTerms) { p.Remaining[0] = withAddressOf(NewParticipant("erin"), bob) }),
			expected: ErrRemainingKeyMismatch,
		},
		{
			name:     "reshare missing a node of the previous epoch",
			state:    NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, NewParticipant("erin")),
			terms:    reshare(nil),
			expected: ErrMissingNodesInProposal,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, ValidateProposal(test.state, test.terms), test.expected)
		})
	}
}

//nolint:funlen
func TestTimeoutCanOnlyBeCalledFromValidState(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"

	tests := []stateChangeTableTest{
		{
			name:          "fresh state cannot time out",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedError: InvalidStateChange(Fresh, TimedOut),
		},
		{
			name:          "complete state cannot time out",
			startingState: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedError: InvalidStateChange(Complete, TimedOut),
		},
		{
			name:          "timed out state cannot time out",
			startingState: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedError: InvalidStateChange(TimedOut, TimedOut),
		},
		{
			name:          "aborted state cannot time out",
			startingState: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedError: InvalidStateChange(Aborted, TimedOut),
		},
		{
			name:          "left state cannot time out",
			startingState: NewCompleteDKGEntry(t, beaconID, Left, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedError: InvalidStateChange(Left, TimedOut),
		},
		{
			name:          "joined state can time out and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Joined, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
		},
		{
			name:          "proposed state can time out and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
		},
		{
			name:          "proposing state can time out and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
		},
		{
			name:          "executing state cannot time out and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
		},
		{
			name:          "accepted state can time out and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
		},
		{
			name:          "rejected state can time out and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Rejected, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.TimedOut()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
		},
	}

	RunStateChangeTest(t, tests)
}

//nolint:funlen
func TestAbortCanOnlyBeCalledFromValidState(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "fresh state cannot be aborted",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: nil,
			expectedError:  InvalidStateChange(Fresh, Aborted),
		},
		{
			name:          "complete state cannot be aborted",
			startingState: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: nil,
			expectedError:  InvalidStateChange(Complete, Aborted),
		},
		{
			name:          "timed out state can be aborted",
			startingState: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
		},
		{
			name:          "aborted state cannot be aborted",
			startingState: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: nil,
			expectedError:  InvalidStateChange(Aborted, Aborted),
		},
		{
			name:          "left state can be aborted and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Left, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			expectedError:  nil,
		},
		{
			name:          "joined state can be aborted and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Joined, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			expectedError:  nil,
		},
		{
			name:          "proposed state can be aborted and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			expectedError:  nil,
		},
		{
			name:          "proposing state can be aborted and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
		},
		{
			name:          "executing state cannot be aborted",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: nil,
			expectedError:  InvalidStateChange(Executing, Aborted),
		},
		{
			name:          "accepted state can be aborted and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			expectedError:  nil,
		},
		{
			name:          "rejected state can be aborted and changes state",
			startingState: NewCompleteDKGEntry(t, beaconID, Rejected, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			expectedError:  nil,
		},
		{
			name:          "non-leader cannot abort",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Aborted(&drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrOnlyLeaderCanRemoteAbort,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestJoiningADKGFromProposal(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	// the state of a fresh joiner proposed an epoch 2 where alice and bob remain
	reshareProposedTo := func(joiner *drand.Participant) *DBState {
		terms := NewValidProposal(beaconID, 2, alice, bob)
		terms.Joining = []*drand.Participant{joiner}
		s, err := NewFreshState(beaconID).Proposed(joiner, terms, &drand.GossipMetadata{Address: alice.Address})
		require.NoError(t, err)
		return s
	}
	tests := []stateChangeTableTest{
		{
			name: "fresh state can join with a valid proposal",
			startingState: func() *DBState {
				s, err := NewFreshState(beaconID).Proposed(bob, NewInitialProposal(beaconID, alice, bob), &drand.GossipMetadata{Address: alice.Address})
				require.NoError(t, err)
				return s
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(alice, nil)
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 1, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					State:         Joined,
					Epoch:         1,
					Leader:        proposal.Leader,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Remaining:     nil,
					Joining:       []*drand.Participant{alice, bob},
					Leaving:       nil,
					FinalGroup:    nil,
					KeyShare:      nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name: "fresh state join fails if self not present in joining",
			startingState: func() *DBState {
				return NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob)
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(alice, nil)
			},
			expectedError: ErrCannotJoinIfNotInJoining,
		},
		{
			name: "joining after first epoch without group file fails",
			startingState: func() *DBState {
				entry := NewCompleteDKGEntry(t, beaconID, Proposed, alice)
				entry.Epoch = 2
				entry.Joining = []*drand.Participant{bob}
				return entry
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(bob, nil)
			},
			expectedError: ErrJoiningAfterFirstEpochNeedsGroupFile,
		},
		{
			name:          "joining after first epoch with the group of the remaining and leaving nodes succeeds",
			startingState: reshareProposedTo(carol),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(carol, NewCompleteDKGEntry(t, beaconID, Complete, alice, bob).FinalGroup)
			},
		},
		{
			name:          "joining fails if a remainer has another key than in the group file",
			startingState: reshareProposedTo(carol),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(carol, NewCompleteDKGEntry(t, beaconID, Complete, alice, withAddressOf(NewParticipant("dave"), bob)).FinalGroup)
			},
			expectedError: ErrRemainingKeyMismatch,
		},
		{
			name: "joining succeeds if a leaver has another key than in the group file",
			startingState: func() *DBState {
				terms := NewValidProposal(beaconID, 2, alice, bob)
				terms.Joining = []*drand.Participant{carol}
				terms.Leaving = []*drand.Participant{withAddressOf(NewParticipant("erin"), NewParticipant("dave"))}
				s, err := NewFreshState(beaconID).Proposed(carol, terms, &drand.GossipMetadata{Address: alice.Address})
				require.NoError(t, err)
				return s
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(carol, NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, NewParticipant("dave")).FinalGroup)
			},
		},
		{
			name:          "joining fails if a remainer is not in the group file",
			startingState: reshareProposedTo(carol),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(carol, NewCompleteDKGEntry(t, beaconID, Complete, alice).FinalGroup)
			},
			expectedError: ErrRemainingAndLeavingNodesMustExistInCurrentEpoch,
		},
		{
			name:          "joining fails if a node of the group file is missing from the proposal",
			startingState: reshareProposedTo(carol),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Joined(carol, NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, NewParticipant("dave")).FinalGroup)
			},
			expectedError: ErrMissingNodesInProposal,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestProposingDKGFromFresh(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "Proposing a valid DKG changes state to Proposing",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewInitialProposal(beaconID, alice, bob))
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 1, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         1,
					State:         Proposing,
					Leader:        alice,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Remaining:     nil,
					Joining:       []*drand.Participant{alice, bob},
					Leaving:       nil,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "Proposing an invalid DKG returns an error",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				invalidProposal := NewValidProposal(beaconID, 0, alice, bob)

				return in.Proposing(alice, invalidProposal)
			},
			expectedResult: nil,
			expectedError:  ErrInvalidEpoch,
		},
		{
			name:          "Proposing a DKG as non-alice returns an error",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				someRandomPerson := NewParticipant("somebody-that-isnt-me.com")

				return in.Proposing(alice, NewInitialProposal(beaconID, someRandomPerson))
			},
			expectedResult: nil,
			expectedError:  ErrCannotProposeAsNonLeader,
		},
		{
			name:          "Proposing a DKG with epoch > 1 when fresh state returns an error",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedResult: nil,
			expectedError:  ErrInvalidEpoch,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestProposingDKGFromNonFresh(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "Proposing a valid DKG from Complete changes state to Proposing",
			startingState: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         2,
					State:         Proposing,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					GenesisSeed:   proposal.GenesisSeed,
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Leader:        alice,
					Remaining:     proposal.Remaining,
					Joining:       nil,
					Leaving:       nil,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "Proposing a valid DKG from Aborted changes state to Proposing",
			startingState: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         2,
					State:         Proposing,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					GenesisSeed:   proposal.GenesisSeed,
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Leader:        alice,
					Remaining:     proposal.Remaining,
					Joining:       nil,
					Leaving:       nil,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "Proposing a valid DKG after Timeout changes state to Proposing",
			startingState: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         2,
					State:         Proposing,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					GenesisSeed:   proposal.GenesisSeed,
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Leader:        alice,
					Remaining:     proposal.Remaining,
					Joining:       nil,
					Leaving:       nil,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "cannot propose a DKG when already joined",
			startingState: NewCompleteDKGEntry(t, beaconID, Joined, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedError: InvalidStateChange(Joined, Proposing),
		},
		{
			name:          "proposing a DKG when leaving returns error",
			startingState: NewCompleteDKGEntry(t, beaconID, Left, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedError: InvalidStateChange(Left, Proposing),
		},
		{
			name:          "proposing a DKG when already proposing returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedError: InvalidStateChange(Proposing, Proposing),
		},
		{
			name:          "proposing a DKG when one has already been proposed returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},

			expectedError: InvalidStateChange(Proposed, Proposing),
		},
		{
			name:          "proposing a DKG during execution returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedError: InvalidStateChange(Executing, Proposing),
		},
		{
			name:          "proposing a DKG after acceptance returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedError: InvalidStateChange(Accepted, Proposing),
		},
		{
			name:          "proposing a DKG after rejection returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Rejected, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedError: InvalidStateChange(Rejected, Proposing),
		},
		{
			name: "proposing a DKG without accepted nodes from prior epoch who didn't make the final group file succeeds",
			startingState: func() *DBState {
				// here we create a complete dkg entry with alice, bob and carol
				entry := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
				g := entry.FinalGroup
				// but we remove carol from the final group file, as if she failed the DKG
				var missingCarol []*key.Node
				for _, n := range g.Nodes {
					if n.Identity.Address() != carol.Address {
						missingCarol = append(missingCarol, n)
					}
				}
				g.Nodes = missingCarol
				entry.FinalGroup = g
				return entry
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Proposing(alice, NewValidProposal(beaconID, 2, alice, bob))
			},
			expectedResult: func() *DBState {
				e := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				e.Epoch = 2
				// final group should be wiped in the updated state
				e.FinalGroup = nil
				return e
			}(),
		},
	}

	RunStateChangeTest(t, tests)
}

//nolint:funlen
func TestProposedDKG(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "Being proposed a valid DKG from Complete changes state to Proposed",
			startingState: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: alice.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         2,
					State:         Proposed,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					GenesisSeed:   proposal.GenesisSeed,
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Leader:        alice,
					Remaining:     proposal.Remaining,
					Joining:       proposal.Joining,
					Leaving:       proposal.Leaving,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "Being proposed a valid DKG with epoch 1 from Fresh state changes state to Proposed",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewInitialProposal(beaconID, alice, bob)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: alice.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedResult: func() *DBState {
				proposal := NewInitialProposal(beaconID, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         1,
					State:         Proposed,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					GenesisSeed:   proposal.GenesisSeed,
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Leader:        alice,
					Remaining:     proposal.Remaining,
					Joining:       proposal.Joining,
					Leaving:       proposal.Leaving,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "Being proposed a valid DKG but without me included in some way returns an error",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewInitialProposal(beaconID, alice, carol)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: alice.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedError: ErrSelfMissingFromProposal,
		},
		{
			name:          "Being proposed a valid DKG with epoch > 1 from Fresh state changes state to Proposed",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: alice.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedResult: func() *DBState {
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				return &DBState{
					BeaconID:      beaconID,
					Epoch:         proposal.Epoch,
					State:         Proposed,
					Threshold:     proposal.Threshold,
					SchemeID:      proposal.SchemeID,
					GenesisTime:   proposal.GenesisTime.AsTime(),
					GenesisSeed:   proposal.GenesisSeed,
					CatchupPeriod: time.Duration(proposal.CatchupPeriodSeconds) * time.Second,
					BeaconPeriod:  time.Duration(proposal.BeaconPeriodSeconds) * time.Second,
					Timeout:       proposal.Timeout.AsTime(),
					Leader:        alice,
					Remaining:     proposal.Remaining,
					Joining:       proposal.Joining,
					Leaving:       nil,
					FinalGroup:    nil,
				}
			}(),
			expectedError: nil,
		},
		{
			name:          "Being proposed a valid DKG from state Executing returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: alice.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedError: InvalidStateChange(Executing, Proposed),
		},
		{
			name:          "Being proposed a DKG by somebody who isn't the alice returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewValidProposal(beaconID, 2, alice, bob)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: carol.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedError: ErrCannotProposeAsNonLeader,
		},
		{
			name:          "Being proposed an otherwise invalid DKG returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Aborted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				me := bob
				proposal := NewValidProposal(beaconID, 0, alice, bob)
				metadata := drand.GossipMetadata{BeaconID: beaconID, Address: alice.Address}
				return in.Proposed(me, proposal, &metadata)
			},
			expectedError: ErrInvalidEpoch,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestAcceptingDKG(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "valid proposal can be accepted",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(bob)
			},
			expectedResult: func() *DBState {
				e := NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob)
				e.Acceptors = []*drand.Participant{bob}
				return e
			}(),
			expectedError: nil,
		},
		{
			name:          "cannot accept a fresh proposal",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(alice)
			},
			expectedError: InvalidStateChange(Fresh, Accepted),
		},
		{
			name:          "cannot accept own proposal",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(alice)
			},
			expectedError: InvalidStateChange(Proposing, Accepted),
		},
		{
			name:          "cannot accept a proposal i've already rejected",
			startingState: NewCompleteDKGEntry(t, beaconID, Rejected, alice),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(alice)
			},
			expectedError: InvalidStateChange(Rejected, Accepted),
		},
		{
			name:          "cannot accept a proposal that has already timed out",
			startingState: PastTimeout(NewCompleteDKGEntry(t, beaconID, Proposed, alice)),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(alice)
			},
			expectedError: ErrTimeoutReached,
		},
		{
			name: "cannot accept a proposal where I am leaving",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Proposed, alice)
				details.Leaving = []*drand.Participant{alice}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(alice)
			},
			expectedError: ErrCannotAcceptProposalWhereLeaving,
		},
		{
			name: "cannot accept a proposal where I am joining",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Proposed, alice)
				details.Joining = []*drand.Participant{alice}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Accepted(alice)
			},
			expectedError: ErrCannotAcceptProposalWhereJoining,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestRejectingDKG(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"

	tests := []stateChangeTableTest{
		{
			name:          "valid proposal can be rejected",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedResult: func() *DBState {
				e := NewCompleteDKGEntry(t, beaconID, Rejected, alice, bob)
				e.Rejectors = []*drand.Participant{alice}
				return e
			}(),
			expectedError: nil,
		},
		{
			name:          "cannot reject a fresh proposal",
			startingState: NewFreshState(beaconID),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedError: InvalidStateChange(Fresh, Rejected),
		},
		{
			name:          "cannot reject own proposal",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedError: InvalidStateChange(Proposing, Rejected),
		},
		{
			name:          "cannot rejected a proposal i've already accepted",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedError: InvalidStateChange(Accepted, Rejected),
		},
		{
			name:          "cannot reject a proposal that has already timed out",
			startingState: PastTimeout(NewCompleteDKGEntry(t, beaconID, Proposed, alice)),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedError: ErrTimeoutReached,
		},
		{
			name: "cannot reject a proposal where I am leaving",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Proposed, alice)
				details.Leaving = []*drand.Participant{alice}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedError: ErrCannotRejectProposalWhereLeaving,
		},
		{
			name: "cannot reject a proposal where I am joining",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Proposed, alice)
				details.Joining = []*drand.Participant{alice}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Rejected(alice)
			},
			expectedError: ErrCannotRejectProposalWhereJoining,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestLeftDKG(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"

	tests := []stateChangeTableTest{
		{
			name: "can leave valid proposal that contains me as a leaver",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Proposed, alice)
				details.Leaving = []*drand.Participant{alice}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Left(alice)
			},
			expectedResult: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Left, alice)
				details.Leaving = []*drand.Participant{alice}
				return details
			}(),
			expectedError: nil,
		},
		{
			name: "can leave valid proposal immediately if I have just joined it",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Joined, alice)
				details.Joining = []*drand.Participant{alice}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Left(alice)
			},
			expectedResult: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Left, alice)
				details.Joining = []*drand.Participant{alice}
				return details
			}(),
			expectedError: nil,
		},
		{
			name:          "trying to leave if not a leaver returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Left(bob)
			},
			expectedError: ErrCannotLeaveIfNotALeaver,
		},
		{
			name: "attempting to leave if timeout has been reached returns an error",
			startingState: func() *DBState {
				details := PastTimeout(NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob))
				details.Leaving = []*drand.Participant{bob}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Left(bob)
			},
			expectedError: ErrTimeoutReached,
		},
		{
			name: "cannot leave if proposal already complete",
			startingState: func() *DBState {
				details := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				details.Leaving = []*drand.Participant{bob}
				return details
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Left(bob)
			},
			expectedError: InvalidStateChange(Complete, Left),
		},
	}

	RunStateChangeTest(t, tests)
}

func TestExecutingDKG(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "executing valid proposal that I have accepted succeeds",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Executing(alice, &drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			expectedError:  nil,
		},
		{
			name:          "executing a valid proposal that I have rejected returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Rejected, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Executing(alice, &drand.GossipMetadata{Address: alice.Address})
			},
			expectedError: InvalidStateChange(Rejected, Executing),
		},
		{
			name:          "executing a proposal after time out returns an error",
			startingState: PastTimeout(NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob)),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Executing(alice, &drand.GossipMetadata{Address: alice.Address})
			},
			expectedError: ErrTimeoutReached,
		},
		{
			name:          "executing a valid proposal that I am not joining or remaining in returns an error (but shouldn't have been possible anyway)",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Executing(alice, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrCannotExecuteIfNotJoinerOrRemainer,
		},
		{
			name: "executing as a leaver transitions me to Left",
			startingState: func() *DBState {
				state := NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob)
				state.Leaving = append(state.Leaving, bob)
				return state
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Executing(bob, &drand.GossipMetadata{Address: alice.Address})
			},
			expectedResult: func() *DBState {
				state := NewCompleteDKGEntry(t, beaconID, Left, alice, bob)
				state.Leaving = append(state.Leaving, bob)
				return state
			}(),
		},
		{
			name:          "a non-leader node attempting to execute the proposal returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Executing(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrOnlyLeaderCanTriggerExecute,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestCompleteDKG(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	finalGroup := key.Group{}
	keyShare := key.Share{}

	tests := []stateChangeTableTest{
		{
			name:          "completing a valid executing proposal succeeds",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(&finalGroup, &keyShare)
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				d.FinalGroup = &finalGroup
				d.GenesisSeed = finalGroup.GetGenesisSeed()
				d.KeyShare = &keyShare
				return d
			}(),
			expectedError: nil,
		},
		{
			name:          "completing a non-executing proposal returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Accepted, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(&finalGroup, &keyShare)
			},
			expectedError: InvalidStateChange(Accepted, Complete),
		},
		{
			name:          "completing a proposal after time out returns an error",
			startingState: PastTimeout(NewCompleteDKGEntry(t, beaconID, Executing, alice, bob)),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(&finalGroup, &keyShare)
			},
			expectedError: ErrTimeoutReached,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestReceivedAcceptance(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"

	tests := []stateChangeTableTest{
		{
			name:          "receiving a valid acceptance for a proposal adds it to the list of acceptors",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedAcceptance(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Acceptors = []*drand.Participant{bob}
				return d
			}(),
			expectedError: nil,
		},
		{
			name:          "receiving an acceptance for a proposal who isn't the person who makes it should error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, bob, alice, carol),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedAcceptance(alice, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrInvalidAcceptor,
		},
		{
			name:          "receiving an acceptance from somebody who isn't a remainer returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				who := NewParticipant("who-is-this.com")
				return in.ReceivedAcceptance(who, &drand.GossipMetadata{Address: who.Address})
			},
			expectedError: ErrUnknownAcceptor,
		},
		{
			name:          "receiving acceptance from non-proposal state returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedAcceptance(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrReceivedAcceptance,
		},
		{
			name: "acceptances are appended to acceptors",
			startingState: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob, carol)
				d.Acceptors = []*drand.Participant{carol}
				return d
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedAcceptance(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob, carol)
				d.Acceptors = []*drand.Participant{carol, bob}
				return d
			}(),
			expectedError: nil,
		},
		{
			name: "duplicate acceptance returns an error",
			startingState: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Acceptors = []*drand.Participant{bob}
				return d
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedAcceptance(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrDuplicateAcceptance,
		},
		{
			name: "if a party has rejected and they send an acceptance, they are moved into acceptance",
			startingState: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Rejectors = []*drand.Participant{bob}
				return d
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedAcceptance(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Acceptors = []*drand.Participant{bob}
				return d
			}(),
			expectedError: nil,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestReceivedRejection(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "receiving a valid rejection for a proposal I made adds it to the list of rejectors",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedRejection(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Rejectors = []*drand.Participant{bob}
				return d
			}(),
			expectedError: nil,
		},
		{
			name:          "receiving a rejection from a person who didn't send it returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, bob, alice),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedRejection(bob, &drand.GossipMetadata{Address: alice.Address})
			},
			expectedError: ErrInvalidRejector,
		},
		{
			name:          "receiving a rejection from somebody who isn't a remainer returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				who := NewParticipant("who-is-this.com")
				return in.ReceivedRejection(who, &drand.GossipMetadata{Address: who.Address})
			},
			expectedError: ErrUnknownRejector,
		},
		{
			name:          "receiving rejection from non-proposing state returns an error",
			startingState: NewCompleteDKGEntry(t, beaconID, TimedOut, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedRejection(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrReceivedRejection,
		},
		{
			name: "rejections are appended to rejectors",
			startingState: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Rejectors = []*drand.Participant{carol}
				return d
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedRejection(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Rejectors = []*drand.Participant{carol, bob}
				return d
			}(),
			expectedError: nil,
		},
		{
			name: "duplicate rejection returns an error",
			startingState: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Rejectors = []*drand.Participant{bob}
				return d
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedRejection(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedError: ErrDuplicateRejection,
		},
		{
			name: "if a party has accepted and they send a rejection, they are moved into rejectors",
			startingState: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Acceptors = []*drand.Participant{bob}
				return d
			}(),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.ReceivedRejection(bob, &drand.GossipMetadata{Address: bob.Address})
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Proposing, alice, bob)
				d.Rejectors = []*drand.Participant{bob}
				return d
			}(),
			expectedError: nil,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestCompletion(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	group := key.Group{
		GenesisSeed: []byte("deadbeef"),
	}
	keyShare := key.Share{}
	tests := []stateChangeTableTest{
		{
			name:          "receiving a valid share and group file succeeds",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(&group, &keyShare)
			},
			expectedResult: func() *DBState {
				d := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob)
				d.KeyShare = &keyShare
				d.FinalGroup = &group
				d.GenesisSeed = group.GenesisSeed
				return d
			}(),
		},
		{
			name:          "cannot complete from non-executing state",
			startingState: NewCompleteDKGEntry(t, beaconID, Proposed, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(&group, &keyShare)
			},
			expectedError: InvalidStateChange(Proposed, Complete),
		},
		{
			name:          "empty group file fails",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(nil, &keyShare)
			},
			expectedError: ErrFinalGroupCannotBeEmpty,
		},

		{
			name:          "empty key share fails",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(in *DBState) (*DBState, error) {
				return in.Complete(&group, nil)
			},
			expectedError: ErrKeyShareCannotBeEmpty,
		},
	}

	RunStateChangeTest(t, tests)
}

func TestFailed(t *testing.T) {
	t.Parallel()
	beaconID := "some-beacon-id"
	tests := []stateChangeTableTest{
		{
			name:          "can call failed from executing",
			startingState: NewCompleteDKGEntry(t, beaconID, Executing, alice, bob),
			transitionFn: func(starting *DBState) (*DBState, error) {
				return starting.Failed()
			},
			expectedResult: NewCompleteDKGEntry(t, beaconID, Failed, alice, bob),
		},
		{
			name:          "can't call failed from fresh",
			startingState: NewFreshState(beaconID),
			transitionFn: func(starting *DBState) (*DBState, error) {
				return starting.Failed()
			},
			expectedError: InvalidStateChange(Fresh, Failed),
		},
		{
			name:          "can't call failed from complete",
			startingState: NewCompleteDKGEntry(t, beaconID, Complete, alice, bob),
			transitionFn: func(starting *DBState) (*DBState, error) {
				return starting.Failed()
			},
			expectedError: InvalidStateChange(Complete, Failed),
		},
	}
	RunStateChangeTest(t, tests)
}

type stateChangeTableTest struct {
	name           string
	startingState  *DBState
	expectedResult *DBState
	expectedError  error
	transitionFn   func(starting *DBState) (*DBState, error)
}

func RunStateChangeTest(t *testing.T, tests []stateChangeTableTest) {
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, err := test.transitionFn(test.startingState)
			require.Equal(t, test.expectedError, err, "expected %s error but got %s", test.expectedError, err)
			if test.expectedResult != nil {
				matching := test.expectedResult.Equals(result)
				require.True(t, matching, fmt.Sprintf("expected:\n %#v \nto equal\n %#v", result, test.expectedResult))
				if !matching {
					fmt.Println("NOTE: the below comparison will show mismatching pointers, but the check actually deep equals everything:")
					require.EqualValues(t, test.expectedResult, result)
				}
			}
		})
	}
}

// withAddressOf returns a copy of p that claims the address of other.
func withAddressOf(p, other *drand.Participant) *drand.Participant {
	return &drand.Participant{Address: other.Address, Key: p.Key, Signature: p.Signature}
}

// withSignatureOf returns a copy of p that holds the signature of other.
func withSignatureOf(p, other *drand.Participant) *drand.Participant {
	return &drand.Participant{Address: p.Address, Key: p.Key, Signature: other.Signature}
}

func NewParticipant(name string) *drand.Participant {
	sch, _ := crypto.GetSchemeFromEnv()
	k, _ := key.NewKeyPair(name, sch)
	pk, _ := k.Public.Key.MarshalBinary()
	return &drand.Participant{
		Address:   name + ":443",
		Key:       pk,
		Signature: k.Public.Signature,
	}
}

// NewCompleteDKGEntry returns a full DKG state (minus some key material) for epoch 1 - consider it the result of the first DKG
func NewCompleteDKGEntry(t *testing.T, beaconID string, status Status, previousLeader *drand.Participant, others ...*drand.Participant) *DBState {
	sch, _ := crypto.GetSchemeFromEnv()
	state := DBState{
		BeaconID:      beaconID,
		Epoch:         1,
		State:         status,
		Threshold:     2,
		Timeout:       time.Unix(2549084715, 0).UTC(), // this will need updated in 2050 :^)
		SchemeID:      sch.Name,
		GenesisTime:   time.Unix(1669718523, 0).UTC(),
		GenesisSeed:   []byte("deadbeef"),
		CatchupPeriod: 5 * time.Second,
		BeaconPeriod:  10 * time.Second,

		Leader:    previousLeader,
		Remaining: append(others, previousLeader),
		Joining:   nil,
		Leaving:   nil,

		Acceptors: nil,
		Rejectors: nil,

		FinalGroup: nil,
		KeyShare:   nil,
	}
	nodes, err := util.TryMapEach[*key.Node](state.Remaining, func(index int, p *drand.Participant) (*key.Node, error) {
		n, err := util.ToKeyNode(index, p, sch)
		return &n, err
	})
	require.NoError(t, err, "error mapping participants to node")

	group := key.Group{
		Threshold:     int(state.Threshold),
		Period:        state.BeaconPeriod,
		Scheme:        sch,
		ID:            state.BeaconID,
		CatchupPeriod: state.CatchupPeriod,
		Nodes:         nodes,
		GenesisTime:   state.GenesisTime.Unix(),
		GenesisSeed:   state.GenesisSeed,
		PublicKey:     nil,
	}

	state.FinalGroup = &group

	return &state
}

func NewInitialProposal(beaconID string, leader *drand.Participant, others ...*drand.Participant) *drand.ProposalTerms {
	sch, _ := crypto.GetSchemeFromEnv()
	return &drand.ProposalTerms{
		BeaconID:             beaconID,
		Epoch:                1,
		Leader:               leader,
		Threshold:            2,
		Timeout:              timestamppb.New(time.Unix(2549084715, 0).UTC()), // this will need updated in 2050 :^)
		GenesisTime:          timestamppb.New(time.Unix(1669718523, 0).UTC()),
		CatchupPeriodSeconds: 5,
		BeaconPeriodSeconds:  10,
		SchemeID:             sch.Name,
		Joining:              append([]*drand.Participant{leader}, others...),
	}
}

func NewValidProposal(beaconID string, epoch uint32, leader *drand.Participant, others ...*drand.Participant) *drand.ProposalTerms {
	sch, _ := crypto.GetSchemeFromEnv()
	return &drand.ProposalTerms{
		BeaconID:             beaconID,
		Epoch:                epoch,
		Leader:               leader,
		Threshold:            2,
		Timeout:              timestamppb.New(time.Unix(2549084715, 0).UTC()), // this will need updated in 2050 :^)
		GenesisTime:          timestamppb.New(time.Unix(1669718523, 0).UTC()),
		GenesisSeed:          []byte("deadbeef"),
		CatchupPeriodSeconds: 5,
		BeaconPeriodSeconds:  10,
		SchemeID:             sch.Name,
		Remaining:            append(others, leader),
	}
}

func PastTimeout(d *DBState) *DBState {
	d.Timeout = time.Now().Add(-1 * time.Minute).UTC()
	return d
}

func TestProposalWithOverlappingRosterIsRejected(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	overlapping := func() *drand.ProposalTerms {
		terms := NewValidProposal(beaconID, 2, alice, bob, carol)
		terms.Leaving = []*drand.Participant{bob, carol}
		return terms
	}

	t.Run("by the leader", func(t *testing.T) {
		t.Parallel()
		state := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
		_, err := state.Proposing(alice, overlapping())
		require.ErrorIs(t, err, ErrDuplicateParticipant)
	})

	t.Run("by the other nodes", func(t *testing.T) {
		t.Parallel()
		state := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob, carol)
		_, err := state.Proposed(bob, overlapping(), &drand.GossipMetadata{Address: alice.Address})
		require.ErrorIs(t, err, ErrDuplicateParticipant)
	})
}

func TestProposedWithoutLeaderIsRejected(t *testing.T) {
	t.Parallel()
	beaconID := "some-wonderful-beacon-id"
	terms := NewValidProposal(beaconID, 2, alice, bob)
	terms.Leader = nil

	_, err := NewCompleteDKGEntry(t, beaconID, Complete, alice, bob).Proposed(bob, terms, &drand.GossipMetadata{Address: alice.Address})
	require.ErrorIs(t, err, ErrCannotProposeAsNonLeader)
}
