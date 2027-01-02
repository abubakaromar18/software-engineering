// Package raft implements the core of the Raft consensus algorithm
// (Ongaro & Ousterhout, "In Search of an Understandable Consensus Algorithm")
// as a deterministic, single-threaded state machine.
//
// A Node never touches the network, the disk or a clock. Time advances only
// when the application calls Tick, messages arrive only through Step, and
// everything the node wants done (persist state, send messages, apply
// committed entries) is handed back through Ready. That split keeps the
// protocol logic free of I/O, which is what makes it possible to test it
// exhaustively under a simulated, adversarial network (see package sim).
package raft

import "fmt"

// NodeID identifies a member of the cluster. Zero is reserved for "nobody".
type NodeID uint64

// None is the absent NodeID: no vote cast, no known leader.
const None NodeID = 0

// Role is the position a node currently holds in the protocol.
type Role int

const (
	Follower Role = iota
	// PreCandidate is the optional Pre-Vote phase (Raft thesis §9.6): the node
	// checks it could win an election before disrupting the cluster with a
	// higher term.
	PreCandidate
	Candidate
	Leader
)

func (r Role) String() string {
	switch r {
	case Follower:
		return "follower"
	case PreCandidate:
		return "pre-candidate"
	case Candidate:
		return "candidate"
	case Leader:
		return "leader"
	default:
		return fmt.Sprintf("Role(%d)", int(r))
	}
}

// Entry is one slot of the replicated log. Entries with empty Data are
// no-ops; a new leader appends one to commit entries from earlier terms.
type Entry struct {
	Term  uint64
	Index uint64
	Data  []byte
}

// HardState is the state that must reach stable storage before the node
// sends any message that depends on it (Figure 2, "Persistent state").
// Commit is persisted as an optimization so a restarted node can re-apply
// its committed prefix without waiting for a leader.
type HardState struct {
	Term   uint64
	Vote   NodeID
	Commit uint64
}

// MsgType enumerates the RPCs exchanged by nodes. Requests and responses are
// separate one-way messages, as they would be on an asynchronous network.
type MsgType int

const (
	MsgPreVote MsgType = iota
	MsgPreVoteResp
	MsgVote
	MsgVoteResp
	// MsgApp is AppendEntries; with no entries it doubles as the heartbeat.
	MsgApp
	MsgAppResp
)

func (t MsgType) String() string {
	switch t {
	case MsgPreVote:
		return "PreVote"
	case MsgPreVoteResp:
		return "PreVoteResp"
	case MsgVote:
		return "Vote"
	case MsgVoteResp:
		return "VoteResp"
	case MsgApp:
		return "App"
	case MsgAppResp:
		return "AppResp"
	default:
		return fmt.Sprintf("MsgType(%d)", int(t))
	}
}

// Message is a single RPC. The meaning of Index and LogTerm depends on Type:
//
//	Vote/PreVote   Index, LogTerm = candidate's last log index and term
//	App            Index, LogTerm = prevLogIndex, prevLogTerm
//	AppResp ok     Index = highest index now known to match the leader
//	AppResp reject Index = the rejected prevLogIndex;
//	               RejectHint, LogTerm = conflict index and term used by the
//	               leader to skip a whole term per round trip (§5.3)
type Message struct {
	Type       MsgType
	From, To   NodeID
	Term       uint64
	Index      uint64
	LogTerm    uint64
	Entries    []Entry
	Commit     uint64
	Reject     bool
	RejectHint uint64
}

func (m Message) String() string {
	s := fmt.Sprintf("%s %d->%d t%d i%d lt%d", m.Type, m.From, m.To, m.Term, m.Index, m.LogTerm)
	if len(m.Entries) > 0 {
		s += fmt.Sprintf(" ents=%d", len(m.Entries))
	}
	if m.Reject {
		s += fmt.Sprintf(" reject hint=%d", m.RejectHint)
	}
	return s
}

// Ready is a batch of work the application must carry out, in this order:
//
//  1. Persist HardState (if non-nil) and Entries. Entries[0].Index says
//     where the stored log is overwritten from; anything after it is dropped.
//  2. Send Messages.
//  3. Apply CommittedEntries to the state machine, in order.
//  4. Call Node.Advance with the same Ready.
//
// Persisting before sending is what lets a node promise a vote or an
// acknowledgement and still keep that promise after a crash.
type Ready struct {
	HardState        *HardState
	Entries          []Entry
	Messages         []Message
	CommittedEntries []Entry
}

// Status is a read-only snapshot of a node, for monitoring and tests.
type Status struct {
	ID        NodeID
	Role      Role
	Term      uint64
	Vote      NodeID
	Lead      NodeID
	Commit    uint64
	Applied   uint64
	LastIndex uint64
}
