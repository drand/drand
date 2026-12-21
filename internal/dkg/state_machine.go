//nolint:lll,dupl
package dkg

// the error messages are very long but go fmt doesn't want them over multiple lines
// the DBState and DBStateTOML structs are quite similar so the linter reports duplicate code

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/drand/drand/v2/common/key"
	"github.com/drand/drand/v2/crypto"
	"github.com/drand/drand/v2/internal/util"
	drand "github.com/drand/drand/v2/protobuf/dkg"
	"github.com/drand/kyber/share/dkg"
)

type Status uint32

const (
	// Fresh is the state all nodes start in - both pre-genesis, and if the network is running but they aren't
	// yet participating
	Fresh Status = iota
	// Proposed implies somebody else has sent me a proposal
	Proposed
	// Proposing implies I have sent the others in the network a proposal
	Proposing
	// Accepted means I have accepted a proposal received from somebody else
	// note Joiners do not accept/reject proposals
	Accepted
	// Rejected means I have rejected a proposal received from somebody else
	// it doesn't automatically abort the DKG, but the leader is advised to abort and suggest some new terms
	Rejected
	// Aborted means the leader has told the network to abort the proposal; a node may have rejected,
	// they may have found an error in the proposal, or any other reason could have occurred
	Aborted
	// Executing means the leader has reviewed accepts/rejects and decided to go ahead with the DKG
	// this implies that the Kyber DKG process has been started
	Executing
	// Complete means the DKG has finished and a new group file has been created successfully
	Complete
	// TimedOut means the proposal timeout has been reached without entering the `Executing` state
	// any node can trigger this for themselves should they identify timeout has been reached
	// it does _not_ guarantee that other nodes have also timed out - a network error or something else
	// could have occurred. If the rest of the network continues, our node will likely transition to `Evicted`
	TimedOut
	// Joined is the state a new proposed group member enters when they have been proposed a DKG and they run the
	// `join` DKG command to signal their acceptance to join the network
	Joined
	// Left is used when a node has left the network by their own choice after a DKG. It's not entirely necessary,
	// an operator could just turn their node off. It's used to determine if an existing state is the current state
	// of the network, or whether epochs have happened in between times
	Left
	// Failed signals that a key sharing execution was attempted, but this node did not see it complete successfully.
	// This could be either due to it being evicted or the DKG not completing for the whole network. Operators should
	// check the node and network status, and manually transition the node to `Left` or create a new proposal depending
	// on the outcome of the DKG
	Failed
)

// MaxParticipants is the highest number of joining, remaining and leaving nodes a proposal can list.
// It is far above the size of any drand network and bounds the work done to validate a proposal.
const MaxParticipants = 1000

var terminalStates = []Status{
	Aborted,
	TimedOut,
	Failed,
}

func (s Status) String() string {
	switch s {
	case Fresh:
		return "Fresh"
	case Proposed:
		return "Proposed"
	case Proposing:
		return "Proposing"
	case Accepted:
		return "Accepted"
	case Rejected:
		return "Rejected"
	case Aborted:
		return "Aborted"
	case Executing:
		return "Executing"
	case Complete:
		return "Complete"
	case TimedOut:
		return "TimedOut"
	case Joined:
		return "Joined"
	case Left:
		return "Left"
	case Failed:
		return "Failed"
	default:
		panic("impossible DKG state received")
	}
}

// DBState !!! if you add a field, make sure you add it to DBStateTOML AND the FromTOML()/TOML() functions too !!!
type DBState struct {
	BeaconID      string
	Epoch         uint32
	State         Status
	Threshold     uint32
	Timeout       time.Time
	SchemeID      string
	GenesisTime   time.Time
	GenesisSeed   []byte
	CatchupPeriod time.Duration
	BeaconPeriod  time.Duration

	Leader    *drand.Participant
	Remaining []*drand.Participant
	Joining   []*drand.Participant
	Leaving   []*drand.Participant

	Acceptors []*drand.Participant
	Rejectors []*drand.Participant

	FinalGroup *key.Group
	KeyShare   *key.Share
}

// Equals does a deep equal comparison on all the values in the `DBState`
//
//nolint:gocyclo
func (d *DBState) Equals(e *DBState) bool {
	if d == nil {
		return e == nil
	}

	if e == nil {
		return false
	}

	return d.BeaconID == e.BeaconID &&
		d.Epoch == e.Epoch &&
		d.State == e.State &&
		d.Threshold == e.Threshold &&
		d.Timeout.Unix() == e.Timeout.Unix() &&
		d.SchemeID == e.SchemeID &&
		d.GenesisTime.Unix() == e.GenesisTime.Unix() &&
		bytes.Equal(d.GenesisSeed, e.GenesisSeed) &&
		d.CatchupPeriod == e.CatchupPeriod &&
		d.BeaconPeriod == e.BeaconPeriod &&
		reflect.DeepEqual(d.Leader, e.Leader) &&
		reflect.DeepEqual(d.Remaining, e.Remaining) &&
		reflect.DeepEqual(d.Joining, e.Joining) &&
		reflect.DeepEqual(d.Leaving, e.Leaving) &&
		reflect.DeepEqual(d.Acceptors, e.Acceptors) &&
		reflect.DeepEqual(d.Rejectors, e.Rejectors) &&
		d.FinalGroup.Equal(e.FinalGroup) &&
		reflect.DeepEqual(d.KeyShare, e.KeyShare)
}

// DBStateTOML is a convenience object for managing de/serialization of DBStates when reading/writing them
// from/to disk.
// Don't forget to update it if you update the `DBState` object!!
type DBStateTOML struct {
	BeaconID       string
	Epoch          uint32
	State          Status
	Threshold      uint32
	Timeout        time.Time
	SchemeID       string
	GenesisTime    time.Time
	GenesisSeed    []byte
	TransitionTime time.Time
	CatchupPeriod  time.Duration
	BeaconPeriod   time.Duration

	Leader    *drand.Participant
	Remaining []*drand.Participant
	Joining   []*drand.Participant
	Leaving   []*drand.Participant

	Acceptors []*drand.Participant
	Rejectors []*drand.Participant

	FinalGroup *key.GroupTOML
	KeyShare   *key.ShareTOML
}

func (d *DBState) TOML() DBStateTOML {
	var finalGroup *key.GroupTOML
	if d.FinalGroup != nil {
		finalGroup = d.FinalGroup.TOML().(*key.GroupTOML)
	}
	var keyShare *key.ShareTOML
	if d.KeyShare != nil {
		keyShare = d.KeyShare.TOML().(*key.ShareTOML)
	}

	return DBStateTOML{
		BeaconID:      d.BeaconID,
		Epoch:         d.Epoch,
		State:         d.State,
		Threshold:     d.Threshold,
		Timeout:       d.Timeout,
		SchemeID:      d.SchemeID,
		GenesisTime:   d.GenesisTime.UTC(),
		GenesisSeed:   d.GenesisSeed,
		CatchupPeriod: d.CatchupPeriod,
		BeaconPeriod:  d.BeaconPeriod,
		Leader:        d.Leader,
		Remaining:     d.Remaining,
		Joining:       d.Joining,
		Leaving:       d.Leaving,
		Acceptors:     d.Acceptors,
		Rejectors:     d.Rejectors,
		FinalGroup:    finalGroup,
		KeyShare:      keyShare,
	}
}

func (d *DBStateTOML) FromTOML() (*DBState, error) {
	var share *key.Share
	if d.KeyShare != nil {
		share = &key.Share{}
		err := share.FromTOML(d.KeyShare)
		if err != nil {
			return nil, err
		}
	}

	var finalGroup *key.Group
	if d.FinalGroup != nil {
		finalGroup = &key.Group{}
		sch, err := crypto.GetSchemeByID(d.SchemeID)
		if err != nil {
			return nil, err
		}
		finalGroup.Scheme = sch
		err = finalGroup.FromTOML(d.FinalGroup)
		if err != nil {
			return nil, err
		}
	}

	return &DBState{
		BeaconID:      d.BeaconID,
		Epoch:         d.Epoch,
		State:         d.State,
		Threshold:     d.Threshold,
		Timeout:       d.Timeout,
		SchemeID:      d.SchemeID,
		GenesisTime:   d.GenesisTime.UTC(),
		GenesisSeed:   d.GenesisSeed,
		CatchupPeriod: d.CatchupPeriod,
		BeaconPeriod:  d.BeaconPeriod,
		Leader:        d.Leader,
		Remaining:     d.Remaining,
		Joining:       d.Joining,
		Leaving:       d.Leaving,
		Acceptors:     d.Acceptors,
		Rejectors:     d.Rejectors,
		FinalGroup:    finalGroup,
		KeyShare:      share,
	}, nil
}

func NewFreshState(beaconID string) *DBState {
	return &DBState{
		BeaconID: beaconID,
		State:    Fresh,
		Timeout:  time.Unix(0, 0).UTC(),
	}
}

func (d *DBState) Apply(me *drand.Participant, packet *drand.GossipPacket) (*DBState, error) {
	switch p := packet.Packet.(type) {
	case *drand.GossipPacket_Proposal:
		return d.Proposed(me, p.Proposal, packet.Metadata)
	case *drand.GossipPacket_Accept:
		return d.ReceivedAcceptance(p.Accept.Acceptor, packet.Metadata)
	case *drand.GossipPacket_Reject:
		return d.ReceivedRejection(p.Reject.Rejector, packet.Metadata)
	case *drand.GossipPacket_Execute:
		return d.Executing(me, packet.Metadata)
	case *drand.GossipPacket_Abort:
		return d.Aborted(packet.Metadata)
	case *drand.GossipPacket_Dkg:
		return nil, errors.New("gossip packets should be handled above")
	}
	return nil, errors.New("invalid DKG gossip packet received")
}

func (d *DBState) Joined(me *drand.Participant, previousGroup *key.Group) (*DBState, error) {
	if !isValidStateChange(d.State, Joined) {
		return nil, InvalidStateChange(d.State, Joined)
	}

	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	if !util.Contains(d.Joining, me) {
		return nil, ErrCannotJoinIfNotInJoining
	}

	if err := validatePreviousGroupForJoiners(d, previousGroup); err != nil {
		return nil, err
	}

	d.State = Joined
	d.FinalGroup = previousGroup
	return d, nil
}

// Proposing is used by the leader to set their own local state when proposing a DKG to the network
func (d *DBState) Proposing(me *drand.Participant, terms *drand.ProposalTerms) (*DBState, error) {
	if !isValidStateChange(d.State, Proposing) {
		return nil, InvalidStateChange(d.State, Proposing)
	}

	if terms.Leader != me {
		return nil, ErrCannotProposeAsNonLeader
	}

	if err := ValidateProposal(d, terms); err != nil {
		return nil, err
	}

	// new joiners cannot be the leader except for genesis
	if d.State == Fresh && terms.Epoch > 1 {
		return nil, ErrInvalidEpoch
	}

	return &DBState{
		BeaconID:      d.BeaconID,
		Epoch:         terms.Epoch,
		State:         Proposing,
		Threshold:     terms.Threshold,
		Timeout:       terms.Timeout.AsTime(),
		SchemeID:      terms.SchemeID,
		CatchupPeriod: time.Duration(terms.CatchupPeriodSeconds) * time.Second,
		BeaconPeriod:  time.Duration(terms.BeaconPeriodSeconds) * time.Second,
		GenesisTime:   terms.GenesisTime.AsTime(),
		GenesisSeed:   d.GenesisSeed, // does not exist until the first DKG has completed
		Leader:        terms.Leader,
		Remaining:     util.Filter(terms.Remaining, util.NonEmpty),
		Joining:       util.Filter(terms.Joining, util.NonEmpty),
		Leaving:       util.Filter(terms.Leaving, util.NonEmpty),
	}, nil
}

// Proposed is used by non-leader nodes to set their own state when they receive a proposal
func (d *DBState) Proposed(me *drand.Participant, terms *drand.ProposalTerms, metadata *drand.GossipMetadata) (*DBState, error) {
	if !isValidStateChange(d.State, Proposed) {
		return nil, InvalidStateChange(d.State, Proposed)
	}

	// it's important to verify that the sender (and by extension the signature of the sender)
	// is the same as the proposed leader, to avoid nodes trying to propose DKGs on behalf of somebody else
	sender := metadata.Address
	if terms.GetLeader().GetAddress() != sender {
		return nil, ErrCannotProposeAsNonLeader
	}

	if err := ValidateProposal(d, terms); err != nil {
		return nil, err
	}

	// if I've received a proposal, I must surely be in it!
	if !util.Contains(terms.Joining, me) && !util.Contains(terms.Remaining, me) && !util.Contains(terms.Leaving, me) {
		return nil, ErrSelfMissingFromProposal
	}

	return &DBState{
		BeaconID:      d.BeaconID,
		Epoch:         terms.Epoch,
		State:         Proposed,
		Threshold:     terms.Threshold,
		Timeout:       terms.Timeout.AsTime(),
		SchemeID:      terms.SchemeID,
		CatchupPeriod: time.Duration(terms.CatchupPeriodSeconds) * time.Second,
		BeaconPeriod:  time.Duration(terms.BeaconPeriodSeconds) * time.Second,
		GenesisTime:   terms.GenesisTime.AsTime(),
		GenesisSeed:   terms.GenesisSeed,
		Leader:        terms.Leader,
		Remaining:     util.Filter(terms.Remaining, util.NonEmpty),
		Joining:       util.Filter(terms.Joining, util.NonEmpty),
		Leaving:       util.Filter(terms.Leaving, util.NonEmpty),
	}, nil
}

func (d *DBState) TimedOut() (*DBState, error) {
	if !isValidStateChange(d.State, TimedOut) {
		return nil, InvalidStateChange(d.State, TimedOut)
	}

	d.State = TimedOut
	return d, nil
}

func (d *DBState) StartAbort() (*DBState, error) {
	if !isValidStateChange(d.State, Aborted) {
		return nil, InvalidStateChange(d.State, Aborted)
	}

	d.State = Aborted
	return d, nil
}

func (d *DBState) Aborted(metadata *drand.GossipMetadata) (*DBState, error) {
	if !isValidStateChange(d.State, Aborted) {
		return nil, InvalidStateChange(d.State, Aborted)
	}

	if d.Leader.Address != metadata.Address {
		return nil, ErrOnlyLeaderCanRemoteAbort
	}

	d.State = Aborted
	return d, nil
}

func (d *DBState) Accepted(me *drand.Participant) (*DBState, error) {
	if !isValidStateChange(d.State, Accepted) {
		return nil, InvalidStateChange(d.State, Accepted)
	}

	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	// Leavers get no say if the rest of the network wants them out
	if util.Contains(d.Leaving, me) {
		return nil, ErrCannotAcceptProposalWhereLeaving
	}

	// Joiners should run the `Join` command instead
	if util.Contains(d.Joining, me) {
		return nil, ErrCannotAcceptProposalWhereJoining
	}

	d.Acceptors = append(d.Acceptors, me)
	d.Rejectors = util.Without(d.Rejectors, me)

	d.State = Accepted
	return d, nil
}

func (d *DBState) Rejected(me *drand.Participant) (*DBState, error) {
	if !isValidStateChange(d.State, Rejected) {
		return nil, InvalidStateChange(d.State, Rejected)
	}

	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	// Joiners should just not run the `Join` command if they don't want to join
	if util.Contains(d.Joining, me) {
		return nil, ErrCannotRejectProposalWhereJoining
	}

	// Leavers get no say if the rest of the network wants them out
	if util.Contains(d.Leaving, me) {
		return nil, ErrCannotRejectProposalWhereLeaving
	}

	d.Rejectors = append(d.Rejectors, me)
	d.Acceptors = util.Without(d.Acceptors, me)

	d.State = Rejected
	return d, nil
}

func (d *DBState) Left(me *drand.Participant) (*DBState, error) {
	if !isValidStateChange(d.State, Left) {
		return nil, InvalidStateChange(d.State, Left)
	}

	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	if !util.Contains(d.Leaving, me) && !util.Contains(d.Joining, me) {
		return nil, ErrCannotLeaveIfNotALeaver
	}

	d.State = Left
	return d, nil
}

func (d *DBState) StartExecuting(me *drand.Participant) (*DBState, error) {
	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	if util.Contains(d.Leaving, me) {
		return d.Left(me)
	}

	if !isValidStateChange(d.State, Executing) {
		return nil, InvalidStateChange(d.State, Executing)
	}

	if !util.EqualParticipant(d.Leader, me) {
		return nil, ErrOnlyLeaderCanTriggerExecute
	}

	d.State = Executing
	return d, nil
}

func (d *DBState) Executing(me *drand.Participant, metadata *drand.GossipMetadata) (*DBState, error) {
	// we check the timeout first as we have additional branches for leaving
	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	// leavers don't need to participate in the execution, so we can check it first
	if util.Contains(d.Leaving, me) && isValidStateChange(d.State, Left) {
		return d.Left(me)
	}

	if !isValidStateChange(d.State, Executing) {
		return nil, InvalidStateChange(d.State, Executing)
	}

	// participants not in the DKG should not be executing!
	if !util.Contains(d.Remaining, me) && !util.Contains(d.Joining, me) {
		return nil, ErrCannotExecuteIfNotJoinerOrRemainer
	}

	if metadata.Address != d.Leader.Address {
		return nil, ErrOnlyLeaderCanTriggerExecute
	}

	d.State = Executing
	return d, nil
}

func (d *DBState) Complete(finalGroup *key.Group, share *key.Share) (*DBState, error) {
	if !isValidStateChange(d.State, Complete) {
		return nil, InvalidStateChange(d.State, Complete)
	}

	if hasTimedOut(d) {
		return nil, ErrTimeoutReached
	}

	if finalGroup == nil {
		return nil, ErrFinalGroupCannotBeEmpty
	}
	if share == nil {
		return nil, ErrKeyShareCannotBeEmpty
	}

	d.State = Complete
	d.FinalGroup = finalGroup
	d.KeyShare = share
	d.GenesisSeed = finalGroup.GetGenesisSeed()
	return d, nil
}

// ReceivedAcceptance is used by nodes when they receive a gossiped acceptance packet
// they needn't necessarily collect _all_ acceptances for executing, but it gives them some insight into
// the state of the DKG when they run the status command
func (d *DBState) ReceivedAcceptance(them *drand.Participant, metadata *drand.GossipMetadata) (*DBState, error) {
	if !isProposalPhase(d) {
		return nil, ErrReceivedAcceptance
	}

	if !util.Contains(d.Remaining, them) {
		return nil, ErrUnknownAcceptor
	}

	if util.Contains(d.Acceptors, them) {
		return nil, ErrDuplicateAcceptance
	}

	if metadata.Address != them.Address {
		return nil, ErrInvalidAcceptor
	}

	d.Acceptors = append(d.Acceptors, them)
	d.Rejectors = util.Without(d.Rejectors, them)

	return d, nil
}

// ReceivedRejection is used by nodes when they receive a gossiped rejection packet
// they may not receive all rejections before executing, but it gives them some insight into
// the state of the DKG when they run the status command
func (d *DBState) ReceivedRejection(them *drand.Participant, metadata *drand.GossipMetadata) (*DBState, error) {
	if !isProposalPhase(d) {
		return nil, ErrReceivedRejection
	}

	if !util.Contains(d.Remaining, them) {
		return nil, ErrUnknownRejector
	}

	if util.Contains(d.Rejectors, them) {
		return nil, ErrDuplicateRejection
	}

	if metadata.Address != them.Address {
		return nil, ErrInvalidRejector
	}

	d.Acceptors = util.Without(d.Acceptors, them)
	d.Rejectors = append(d.Rejectors, them)

	return d, nil
}

func (d *DBState) Failed() (*DBState, error) {
	if !isValidStateChange(d.State, Failed) {
		return nil, InvalidStateChange(d.State, Failed)
	}
	d.State = Failed
	return d, nil
}

func InvalidStateChange(from, to Status) error {
	return fmt.Errorf("invalid transition attempt from %s to %s", from.String(), to.String())
}

var ErrMissingTerms = errors.New("proposal terms cannot be empty")
var ErrTimeoutReached = errors.New("timeout has been reached")
var ErrInvalidBeaconID = errors.New("BeaconID was invalid")
var ErrInvalidScheme = errors.New("the scheme proposed does not exist")
var ErrGenesisTimeNotEqual = errors.New("genesis time cannot be changed after the initial DKG")
var ErrNoGenesisSeedForFirstEpoch = errors.New("the genesis seed is created during the first epoch, so you can't provide it in the proposal")
var ErrGenesisTimeNotConsistentWithProposal = errors.New("the genesis time in the group file provided did not match the one from the proposal")
var ErrGenesisSeedCannotChange = errors.New("genesis seed cannot change after the first epoch")
var ErrSelfMissingFromProposal = errors.New("you must include yourself in a proposal")
var ErrCannotJoinIfNotInJoining = errors.New("you cannot join a proposal in which you are not a joiner")
var ErrJoiningAfterFirstEpochNeedsGroupFile = errors.New("joining after the first epoch requires a previous group file")
var ErrInvalidEpoch = errors.New("the epoch provided was invalid")
var ErrLeaderCantJoinAfterFirstEpoch = errors.New("you cannot lead a DKG and join at the same time (unless it is epoch 1)")
var ErrLeaderNotRemaining = errors.New("you cannot lead a DKG and leave at the same time")
var ErrLeaderNotJoining = errors.New("the leader must join in the first epoch")
var ErrOnlyJoinersAllowedForFirstEpoch = errors.New("participants can only be joiners for the first epoch")
var ErrNoNodesRemaining = errors.New("cannot propose a network without nodes remaining")
var ErrMissingNodesInProposal = errors.New("some node(s) in the current epoch are missing from the proposal - they should be remaining or leaving")
var ErrCannotProposeAsNonLeader = errors.New("cannot make a proposal where you are not the leader")
var ErrThresholdHigherThanNodeCount = errors.New("the threshold cannot be higher than the count of remaining + joining nodes")
var ErrNodeCountTooLow = errors.New("the new node count cannot be lower than the prior threshold")
var ErrThresholdTooLow = errors.New("the threshold is below the minimum required to allow effective secret recovery given the node count")
var ErrRemainingAndLeavingNodesMustExistInCurrentEpoch = errors.New("remaining and leaving nodes contained a node that does not exist in the current epoch - they must be added as joiners")
var ErrCannotAcceptProposalWhereLeaving = errors.New("you cannot accept a proposal where your node is leaving")
var ErrCannotAcceptProposalWhereJoining = errors.New("you cannot accept a proposal where your node is joining - run the join command instead")
var ErrCannotRejectProposalWhereLeaving = errors.New("you cannot reject a proposal where your node is leaving")
var ErrCannotRejectProposalWhereJoining = errors.New("you cannot reject a proposal where your node is joining (just turn your node off)")
var ErrCannotLeaveIfNotALeaver = errors.New("you cannot execute leave if you were not included as a leaver in the proposal")
var ErrOnlyLeaderCanTriggerExecute = errors.New("only the leader can trigger the execution")
var ErrOnlyLeaderCanRemoteAbort = errors.New("only the leader can remotely abort the DKG")
var ErrCannotExecuteIfNotJoinerOrRemainer = errors.New("you cannot start execution if you are not a remainer or joiner to the DKG")
var ErrUnknownAcceptor = errors.New("somebody unknown tried to accept the proposal")
var ErrDuplicateAcceptance = errors.New("this participant already accepted the proposal")
var ErrInvalidAcceptor = errors.New("the node that signed this message is not the one claiming be accepting")
var ErrInvalidRejector = errors.New("the node that signed this message is not the one claiming be rejecting")
var ErrUnknownRejector = errors.New("somebody unknown tried to reject the proposal")
var ErrDuplicateRejection = errors.New("this participant already rejected the proposal")
var ErrFinalGroupCannotBeEmpty = errors.New("you cannot complete a DKG with a nil final group")
var ErrKeyShareCannotBeEmpty = errors.New("you cannot complete a DKG with a nil key share")
var ErrReceivedAcceptance = errors.New("received acceptance but not during proposal phase")
var ErrReceivedRejection = errors.New("received rejection but not during proposal phase")
var ErrTooManyParticipants = fmt.Errorf("a proposal cannot contain more than %d participants", MaxParticipants)
var ErrEmptyParticipant = errors.New("joining and remaining nodes must have an address and a public key, leaving nodes an address")
var ErrDuplicateParticipant = errors.New("an address or public key appears more than once in the joining and remaining nodes, or an address in the remaining and leaving nodes, or a node leaves and joins unchanged")
var ErrJoinerKeyInCurrentEpoch = errors.New("joining nodes cannot use the public key of a node of the current epoch")
var ErrRemainingKeyMismatch = errors.New("remaining nodes must keep the public key they have in the current epoch")
var ErrMissingPreviousGroup = errors.New("cannot validate a reshare without the group of the current epoch")

// isValidStateChange details all the viable state changes
//
//nolint:gocyclo
func isValidStateChange(current, next Status) bool {
	switch current {
	case Fresh:
		return next == Proposing || next == Proposed
	case Joined:
		return next == Left || next == Executing || next == Aborted || next == TimedOut
	case Proposing:
		return next == Executing || next == Aborted || next == TimedOut
	case Proposed:
		return next == Accepted || next == Rejected || next == Joined || next == Left || next == Aborted || next == TimedOut
	case Accepted:
		return next == Executing || next == Aborted || next == TimedOut
	case Rejected:
		// in principle this _could_ allow Executing too, but in practice shouldn't
		return next == Aborted || next == TimedOut
	case Executing:
		return next == Complete || next == TimedOut || next == Failed
	case Complete:
		return next == Proposing || next == Proposed
	case Left:
		return next == Joined || next == Aborted || next == Proposed
	case Aborted:
		return next == Proposing || next == Proposed
	case TimedOut:
		return next == Proposing || next == Proposed || next == Aborted
	case Failed:
		// a node can be `Failed` but still be included in the group file under some (magical) circumstances.
		// In such a case, it should be added as a remainer on the next DKG rather than a joiner.
		return next == Proposing || next == Proposed || next == Left || next == Aborted
	}
	return false
}

func hasTimedOut(details *DBState) bool {
	now := time.Now()
	return details.Timeout.Before(now) || details.Timeout.Equal(now)
}

func ValidateProposal(currentState *DBState, terms *drand.ProposalTerms) error {
	if err := validateTerms(currentState, terms); err != nil {
		return err
	}

	sch, err := crypto.SchemeFromName(terms.SchemeID)
	if err != nil {
		return ErrInvalidScheme
	}

	// the signatures of the joiners are costly to verify, so they come after every other check
	return validateJoinerSignatures(terms, sch)
}

func validateTerms(currentState *DBState, terms *drand.ProposalTerms) error {
	if err := validateForAllDKGs(currentState, terms); err != nil {
		return err
	}

	// some terms (such as genesis seed) get set during the first epoch
	// additionally, we can't have remainers, `GenesisTime` == `TransitionTime`, amongst other things
	if terms.Epoch == 1 {
		return validateFirstEpoch(terms)
	}

	if err := validateReshareTerms(currentState, terms); err != nil {
		return err
	}

	// nodes joining after the first epoch accept some things at face value
	// nodes already in the network shouldn't accept e.g. a change of genesis time
	if currentState.State != Fresh {
		return validateReshareForRemainers(currentState, terms)
	}

	return nil
}

func validateForAllDKGs(currentState *DBState, terms *drand.ProposalTerms) error {
	if terms == nil {
		return ErrMissingTerms
	}

	// it shouldn't really be possible for the wrong beaconID to make its way here, but better safe than sorry :)
	if currentState.BeaconID != terms.BeaconID {
		return ErrInvalidBeaconID
	}

	if err := validateParticipants(terms); err != nil {
		return err
	}

	if _, err := crypto.SchemeFromName(terms.SchemeID); err != nil {
		return ErrInvalidScheme
	}

	if terms.Timeout.AsTime().Before(time.Now()) {
		return ErrTimeoutReached
	}

	nodeCount := len(terms.Joining) + len(terms.Remaining)
	if int(terms.Threshold) > nodeCount {
		return ErrThresholdHigherThanNodeCount
	}

	if int(terms.Threshold) < dkg.MinimumT(nodeCount) {
		return ErrThresholdTooLow
	}

	return validateEpoch(currentState, terms)
}

// validateParticipants bounds the size of a proposal and rejects empty or repeated participants.
// A leaving node can also be listed as joining: that is how a node changes its key or address in a reshare.
func validateParticipants(terms *drand.ProposalTerms) error {
	count := len(terms.GetJoining()) + len(terms.GetRemaining()) + len(terms.GetLeaving())
	if count > MaxParticipants {
		return ErrTooManyParticipants
	}

	addresses := make(map[string]bool, count)
	keys := make(map[string]bool, count)
	for _, p := range util.Concat(terms.GetJoining(), terms.GetRemaining()) {
		if p.GetAddress() == "" || len(p.GetKey()) == 0 {
			return ErrEmptyParticipant
		}
		if addresses[p.GetAddress()] || keys[string(p.GetKey())] {
			return ErrDuplicateParticipant
		}
		addresses[p.GetAddress()] = true
		keys[string(p.GetKey())] = true
	}

	joiners := make(map[string][]byte, len(terms.GetJoining()))
	for _, p := range terms.GetJoining() {
		joiners[p.GetAddress()] = p.GetKey()
	}

	previous := make(map[string]bool, len(terms.GetRemaining())+len(terms.GetLeaving()))
	for _, p := range terms.GetRemaining() {
		previous[p.GetAddress()] = true
	}
	for _, p := range terms.GetLeaving() {
		if p.GetAddress() == "" {
			return ErrEmptyParticipant
		}
		if previous[p.GetAddress()] {
			return ErrDuplicateParticipant
		}
		// a node can leave and join again to change its key, but not unchanged: it would leave after the DKG
		if k, ok := joiners[p.GetAddress()]; ok && bytes.Equal(k, p.GetKey()) {
			return ErrDuplicateParticipant
		}
		previous[p.GetAddress()] = true
	}
	return nil
}

func validateJoinerSignatures(terms *drand.ProposalTerms, targetSch *crypto.Scheme) error {
	for _, participant := range terms.Joining {
		id, err := key.IdentityFromProto(participant, targetSch)
		if err != nil {
			return fmt.Errorf("%w, participant error: %s, expected: %s", key.ErrInvalidKeyScheme, err.Error(), targetSch.Name)
		}
		if err := id.ValidSignature(); err != nil {
			return key.ErrInvalidKeyScheme
		}
	}
	return nil
}

func validateEpoch(currentState *DBState, terms *drand.ProposalTerms) error {
	// epochs should be monotonically increasing
	if terms.Epoch < currentState.Epoch {
		return ErrInvalidEpoch
	}

	// aborted or timed out DKGs can be reattempted at the same epoch
	if terms.Epoch == currentState.Epoch && currentState.State != Aborted && currentState.State != TimedOut && currentState.State != Failed {
		return ErrInvalidEpoch
	}

	// if we have some leftover state after having left the network, we can accept higher epochs
	if terms.Epoch > currentState.Epoch+1 && (currentState.State != Left && currentState.State != Fresh) && !migratedFromGroupFile(currentState) {
		return ErrInvalidEpoch
	}

	return nil
}

// migratedFromGroupFile reports whether the state was rebuilt by MigrateFromGroupfile, e.g. by a daemon restarting
// with a group file but no DKG database. Such a state is always at epoch 1, whatever the network's epoch, so it
// must accept any higher one. The roster is still checked against its group in validateReshareForRemainers.
func migratedFromGroupFile(d *DBState) bool {
	return d.Epoch == 1 && d.State == Complete && d.Leader != nil && d.Leader.Signature == nil
}

func validateFirstEpoch(terms *drand.ProposalTerms) error {
	if len(terms.GenesisSeed) != 0 {
		return ErrNoGenesisSeedForFirstEpoch
	}

	if terms.Remaining != nil || terms.Leaving != nil {
		return ErrOnlyJoinersAllowedForFirstEpoch
	}

	if !util.Contains(terms.Joining, terms.Leader) {
		return ErrLeaderNotJoining
	}

	if len(terms.Joining) < int(terms.Threshold) {
		return ErrThresholdHigherThanNodeCount
	}
	return nil
}

func validateReshareTerms(currentState *DBState, terms *drand.ProposalTerms) error {
	if len(terms.Remaining) == 0 {
		return ErrNoNodesRemaining
	}

	if util.Contains(terms.Joining, terms.Leader) {
		return ErrLeaderCantJoinAfterFirstEpoch
	}

	// there's no theoretical reason the leader can't be leaving, but from a practical perspective
	// it makes sense in case e.g. the DKG fails or aborts
	if util.Contains(terms.Leaving, terms.Leader) || !util.Contains(terms.Remaining, terms.Leader) {
		return ErrLeaderNotRemaining
	}

	if len(terms.Remaining) < int(currentState.Threshold) {
		return ErrNodeCountTooLow
	}

	return nil
}

func validateReshareForRemainers(currentState *DBState, terms *drand.ProposalTerms) error {
	if terms.GenesisTime.AsTime().Unix() != currentState.GenesisTime.Unix() {
		return fmt.Errorf("%w: %d != %d",
			ErrGenesisTimeNotEqual,
			terms.GenesisTime.AsTime().Unix(),
			currentState.GenesisTime.Unix(),
		)
	}

	if !bytes.Equal(terms.GenesisSeed, currentState.GenesisSeed) {
		return ErrGenesisSeedCannotChange
	}

	if err := validateRosterAgainstGroup(currentState.FinalGroup, terms.Remaining, terms.Leaving, terms.Joining); err != nil {
		return err
	}

	if len(terms.Remaining) < int(currentState.Threshold) {
		return ErrNodeCountTooLow
	}

	return nil
}

// validateRosterAgainstGroup checks that the remaining and leaving nodes are exactly the nodes of the group,
// and that no joining node uses the key of one of them.
// Remaining nodes must also hold the public key they have in the group; leaving nodes match by address only,
// as a proposal can list them with a newer key than the group does and nothing relies on it.
// Signatures are not compared: groups migrated from v1 do not hold the v2 ones.
func validateRosterAgainstGroup(group *key.Group, remaining, leaving, joining []*drand.Participant) error {
	if group == nil {
		return ErrMissingPreviousGroup
	}

	groupKeys := make(map[string][]byte, len(group.Nodes))
	memberKeys := make(map[string]bool, len(group.Nodes))
	for _, node := range group.Nodes {
		k, err := node.Key.MarshalBinary()
		if err != nil {
			return err
		}
		groupKeys[node.Address()] = k
		memberKeys[string(k)] = true
	}

	// a member listed as leaving at its address and as joining at another would run the DKG and then leave
	for _, p := range joining {
		if memberKeys[string(p.GetKey())] {
			return ErrJoinerKeyInCurrentEpoch
		}
	}

	for _, p := range remaining {
		k, ok := groupKeys[p.GetAddress()]
		if !ok {
			return ErrRemainingAndLeavingNodesMustExistInCurrentEpoch
		}
		if !bytes.Equal(k, p.GetKey()) {
			return ErrRemainingKeyMismatch
		}
		// a node of the group can only be matched once
		delete(groupKeys, p.GetAddress())
	}

	for _, p := range leaving {
		if _, ok := groupKeys[p.GetAddress()]; !ok {
			return ErrRemainingAndLeavingNodesMustExistInCurrentEpoch
		}
		delete(groupKeys, p.GetAddress())
	}

	if len(groupKeys) != 0 {
		return ErrMissingNodesInProposal
	}

	return nil
}

func validatePreviousGroupForJoiners(d *DBState, previousGroup *key.Group) error {
	// joiners after the first epoch must pass a group file in order to determine
	// that the proposal is valid (e.g. the `GenesisTime` and `Remaining` group are correct)
	if previousGroup == nil {
		if d.Epoch == 1 {
			return nil
		}
		return ErrJoiningAfterFirstEpochNeedsGroupFile
	}

	if previousGroup.GenesisTime != d.GenesisTime.Unix() {
		return ErrGenesisTimeNotConsistentWithProposal
	}

	if !bytes.Equal(previousGroup.GenesisSeed, d.GenesisSeed) {
		return ErrGenesisSeedCannotChange
	}

	return validateRosterAgainstGroup(previousGroup, d.Remaining, d.Leaving, d.Joining)
}

func isProposalPhase(d *DBState) bool {
	//nolint:exhaustive
	switch d.State {
	case Proposing:
		return true
	case Proposed:
		return true
	case Accepted:
		return true
	case Rejected:
		return true
	case Joined:
		return true
	default:
		return false
	}
}
