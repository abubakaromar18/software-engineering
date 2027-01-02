package raft

import (
	"bytes"
	"errors"
	"log/slog"
	"math/rand"
	"slices"
)

// ErrNotLeader is returned by Propose on a node that is not the leader.
// Callers should retry against Status().Lead.
var ErrNotLeader = errors.New("raft: not the leader")

// progress is the leader's view of one follower (Figure 2, "Volatile state
// on leaders").
type progress struct {
	match uint64 // highest index known to be replicated on the follower
	next  uint64 // index of the next entry to send
	// recentActive records whether the follower answered during the current
	// election timeout; CheckQuorum uses it.
	recentActive bool
}

type voteResult int

const (
	votePending voteResult = iota
	voteWon
	voteLost
)

// Node is one Raft participant. It is not safe for concurrent use: the
// application drives it from a single goroutine, calling Tick, Step and
// Propose, then draining Ready and calling Advance before the next input.
type Node struct {
	id     NodeID
	peers  []NodeID
	quorum int

	// Persistent state.
	term uint64
	vote NodeID
	log  *raftLog

	// Volatile state.
	role  Role
	lead  NodeID
	prs   map[NodeID]*progress // leader only
	votes map[NodeID]bool      // candidates only
	msgs  []Message

	electionElapsed           int
	heartbeatElapsed          int
	electionTimeout           int
	heartbeatTimeout          int
	randomizedElectionTimeout int

	maxEntries  uint64
	preVote     bool
	checkQuorum bool
	rng         *rand.Rand
	logger      *slog.Logger

	// stableHS is the HardState last handed out through Ready.
	stableHS HardState
}

// NewNode creates a node, restoring any state found in cfg.Storage. A node
// always starts as a follower.
func NewNode(cfg Config) (*Node, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	hs, ents, err := cfg.Storage.InitialState()
	if err != nil {
		return nil, err
	}
	log, err := newLog(ents, hs.Commit)
	if err != nil {
		return nil, err
	}
	n := &Node{
		id:               cfg.ID,
		peers:            cfg.Peers,
		quorum:           len(cfg.Peers)/2 + 1,
		term:             hs.Term,
		vote:             hs.Vote,
		log:              log,
		electionTimeout:  cfg.ElectionTick,
		heartbeatTimeout: cfg.HeartbeatTick,
		maxEntries:       uint64(cfg.MaxEntriesPerMsg),
		preVote:          cfg.PreVote,
		checkQuorum:      cfg.CheckQuorum,
		rng:              rand.New(rand.NewSource(cfg.Seed)),
		logger:           cfg.Logger.With("node", uint64(cfg.ID)),
		stableHS:         hs,
	}
	n.becomeFollower(n.term, None)
	return n, nil
}

// Status reports the node's current state.
func (n *Node) Status() Status {
	return Status{
		ID: n.id, Role: n.role, Term: n.term, Vote: n.vote, Lead: n.lead,
		Commit: n.log.committed, Applied: n.log.applied, LastIndex: n.log.lastIndex(),
	}
}

// Propose appends data to the log if this node is the leader and returns the
// index and term the entry was given. The entry is committed once it shows
// up in Ready.CommittedEntries with that same term; if a different entry
// appears at that index, the proposal was lost in a leader change.
func (n *Node) Propose(data []byte) (index, term uint64, err error) {
	if n.role != Leader {
		return 0, 0, ErrNotLeader
	}
	n.appendEntry(bytes.Clone(data))
	n.bcastAppend()
	return n.log.lastIndex(), n.term, nil
}

// Tick advances the node's logical clock by one unit.
func (n *Node) Tick() {
	if n.role == Leader {
		n.tickLeader()
	} else {
		n.tickElection()
	}
}

func (n *Node) tickElection() {
	n.electionElapsed++
	if n.electionElapsed >= n.randomizedElectionTimeout {
		n.electionElapsed = 0
		n.campaign(n.preVote)
	}
}

func (n *Node) tickLeader() {
	n.heartbeatElapsed++
	n.electionElapsed++
	if n.electionElapsed >= n.electionTimeout {
		n.electionElapsed = 0
		if n.checkQuorum && !n.quorumActive() {
			n.logger.Info("stepping down: lost contact with quorum", "term", n.term)
			n.becomeFollower(n.term, None)
			return
		}
	}
	if n.heartbeatElapsed >= n.heartbeatTimeout {
		n.heartbeatElapsed = 0
		n.bcastAppend()
	}
}

// quorumActive reports whether a majority (self included) answered during
// the election timeout that just ended, and starts a new observation window.
func (n *Node) quorumActive() bool {
	active := 0
	for id, pr := range n.prs {
		if id == n.id || pr.recentActive {
			active++
		}
		pr.recentActive = false
	}
	return active >= n.quorum
}

// inLease reports whether the node has heard from a leader recently enough
// that a vote request must come from a node that is partitioned or slow.
func (n *Node) inLease() bool {
	return n.checkQuorum && n.recentLeader()
}

// recentLeader reports whether a leader was heard from within the minimum
// election timeout.
func (n *Node) recentLeader() bool {
	return n.lead != None && n.electionElapsed < n.electionTimeout
}

// --- role transitions ----------------------------------------------------

func (n *Node) reset(term uint64) {
	if term != n.term {
		n.term = term
		n.vote = None
	}
	n.lead = None
	n.electionElapsed = 0
	n.heartbeatElapsed = 0
	n.randomizedElectionTimeout = n.electionTimeout + n.rng.Intn(n.electionTimeout)
	n.prs = nil
	n.votes = nil
}

func (n *Node) becomeFollower(term uint64, lead NodeID) {
	n.reset(term)
	n.role = Follower
	n.lead = lead
}

func (n *Node) becomePreCandidate() {
	// Pre-Vote deliberately leaves the term and vote untouched.
	n.reset(n.term)
	n.role = PreCandidate
	n.votes = map[NodeID]bool{}
}

func (n *Node) becomeCandidate() {
	n.reset(n.term + 1)
	n.vote = n.id
	n.role = Candidate
	n.votes = map[NodeID]bool{}
}

func (n *Node) becomeLeader() {
	n.reset(n.term)
	n.role = Leader
	n.lead = n.id
	n.prs = make(map[NodeID]*progress, len(n.peers))
	for _, p := range n.peers {
		n.prs[p] = &progress{next: n.log.lastIndex() + 1}
	}
	n.logger.Info("became leader", "term", n.term, "lastIndex", n.log.lastIndex())
	// A leader may only count replicas for entries of its own term (§5.4.2),
	// so it commits a no-op to bring earlier entries along with it.
	n.appendEntry(nil)
	n.bcastAppend()
}

// campaign starts a (pre-)election.
func (n *Node) campaign(pre bool) {
	var voteType MsgType
	var term uint64
	if pre {
		n.becomePreCandidate()
		voteType, term = MsgPreVote, n.term+1
	} else {
		n.becomeCandidate()
		voteType, term = MsgVote, n.term
	}
	n.logger.Debug("campaigning", "role", n.role, "term", term)
	if n.poll(n.id, true) == voteWon { // single-node cluster
		n.electionWon(pre)
		return
	}
	for _, p := range n.peers {
		if p == n.id {
			continue
		}
		n.send(Message{Type: voteType, To: p, Term: term, Index: n.log.lastIndex(), LogTerm: n.log.lastTerm()})
	}
}

func (n *Node) electionWon(pre bool) {
	if pre {
		n.campaign(false)
	} else {
		n.becomeLeader()
	}
}

// poll records a vote and tallies the election.
func (n *Node) poll(from NodeID, granted bool) voteResult {
	if _, seen := n.votes[from]; !seen {
		n.votes[from] = granted
	}
	yes, no := 0, 0
	for _, v := range n.votes {
		if v {
			yes++
		} else {
			no++
		}
	}
	switch {
	case yes >= n.quorum:
		return voteWon
	case no >= n.quorum:
		return voteLost
	default:
		return votePending
	}
}

// --- message handling ----------------------------------------------------

// Step feeds a message from the network into the node.
func (n *Node) Step(m Message) {
	if m.To != n.id {
		return
	}
	switch {
	case m.Term > n.term:
		if (m.Type == MsgVote || m.Type == MsgPreVote) && n.inLease() {
			n.logger.Debug("ignoring vote request during leader lease", "from", uint64(m.From), "term", m.Term)
			return
		}
		switch {
		case m.Type == MsgPreVote:
			// A pre-vote asks about a future term; it must not move ours.
		case m.Type == MsgPreVoteResp && !m.Reject:
			// A granted pre-vote carries the term we would campaign in.
		default:
			lead := None
			if m.Type == MsgApp {
				lead = m.From
			}
			n.becomeFollower(m.Term, lead)
		}
	case m.Term < n.term:
		// A stale sender learns our term from the reply and steps down.
		switch m.Type {
		case MsgApp:
			n.send(Message{Type: MsgAppResp, To: m.From, Reject: true})
		case MsgVote, MsgPreVote:
			n.send(Message{Type: respType(m.Type), To: m.From, Reject: true})
		}
		return
	}

	if m.Type == MsgVote || m.Type == MsgPreVote {
		n.handleVoteRequest(m)
		return
	}
	switch n.role {
	case Follower:
		n.stepFollower(m)
	case PreCandidate, Candidate:
		n.stepCandidate(m)
	case Leader:
		n.stepLeader(m)
	}
}

func respType(t MsgType) MsgType {
	if t == MsgPreVote {
		return MsgPreVoteResp
	}
	return MsgVoteResp
}

func (n *Node) handleVoteRequest(m Message) {
	var canVote bool
	if m.Type == MsgPreVote {
		// Thesis §9.6: refuse a pre-vote while a leader is known to be alive,
		// so a node returning from a partition cannot start an election.
		canVote = m.Term > n.term && !n.recentLeader()
	} else {
		canVote = n.vote == m.From || (n.vote == None && n.lead == None)
	}
	if canVote && n.log.isUpToDate(m.Index, m.LogTerm) {
		if m.Type == MsgVote {
			n.vote = m.From
			n.electionElapsed = 0
		}
		n.send(Message{Type: respType(m.Type), To: m.From, Term: m.Term})
		return
	}
	n.send(Message{Type: respType(m.Type), To: m.From, Reject: true})
}

func (n *Node) stepFollower(m Message) {
	if m.Type == MsgApp {
		n.electionElapsed = 0
		n.lead = m.From
		n.handleAppend(m)
	}
}

func (n *Node) stepCandidate(m Message) {
	switch m.Type {
	case MsgApp:
		// Another node won this term.
		n.becomeFollower(m.Term, m.From)
		n.handleAppend(m)
	case MsgPreVoteResp, MsgVoteResp:
		pre := n.role == PreCandidate
		if (m.Type == MsgPreVoteResp) != pre {
			return // a late answer from a previous phase
		}
		switch n.poll(m.From, !m.Reject) {
		case voteWon:
			n.electionWon(pre)
		case voteLost:
			n.becomeFollower(n.term, None)
		}
	}
}

func (n *Node) stepLeader(m Message) {
	if m.Type != MsgAppResp {
		return
	}
	pr := n.prs[m.From]
	if pr == nil {
		return
	}
	pr.recentActive = true
	if m.Reject {
		if m.Index != pr.next-1 {
			return // answers an append we have already moved past
		}
		pr.next = max(n.nextAfterReject(m), pr.match+1, 1)
		n.sendAppend(m.From)
		return
	}
	pr.match = max(pr.match, m.Index)
	pr.next = max(pr.next, m.Index+1)
	if n.maybeCommit() {
		n.bcastAppend()
	} else if pr.next <= n.log.lastIndex() {
		n.sendAppend(m.From)
	}
}

// nextAfterReject picks where to resume replication after a rejection, using
// the follower's hint to skip a whole conflicting term per round trip.
func (n *Node) nextAfterReject(m Message) uint64 {
	if m.LogTerm != 0 {
		if i := n.log.lastIndexOfTerm(m.LogTerm, m.Index); i > 0 {
			return i + 1
		}
	}
	return m.RejectHint
}

func (n *Node) handleAppend(m Message) {
	if m.Index < n.log.committed {
		n.send(Message{Type: MsgAppResp, To: m.From, Index: n.log.committed})
		return
	}
	if lastNew, ok := n.log.maybeAppend(m.Index, m.LogTerm, m.Commit, m.Entries); ok {
		n.send(Message{Type: MsgAppResp, To: m.From, Index: lastNew})
		return
	}
	hint, hintTerm := n.log.conflictHint(m.Index)
	n.send(Message{Type: MsgAppResp, To: m.From, Index: m.Index, Reject: true, RejectHint: hint, LogTerm: hintTerm})
}

// --- leader replication --------------------------------------------------

func (n *Node) appendEntry(data []byte) {
	e := Entry{Term: n.term, Index: n.log.lastIndex() + 1, Data: data}
	n.log.append(e)
	self := n.prs[n.id]
	self.match, self.next = e.Index, e.Index+1
	n.maybeCommit()
}

// maybeCommit advances the commit index to the highest index replicated on a
// majority, provided that entry belongs to the current term.
func (n *Node) maybeCommit() bool {
	matches := make([]uint64, 0, len(n.prs))
	for _, pr := range n.prs {
		matches = append(matches, pr.match)
	}
	slices.Sort(matches)
	candidate := matches[len(matches)-n.quorum]
	if t, _ := n.log.term(candidate); candidate > n.log.committed && t == n.term {
		n.log.commitTo(candidate)
		return true
	}
	return false
}

func (n *Node) bcastAppend() {
	for _, p := range n.peers {
		if p != n.id {
			n.sendAppend(p)
		}
	}
}

func (n *Node) sendAppend(to NodeID) {
	pr := n.prs[to]
	prev := pr.next - 1
	prevTerm, _ := n.log.term(prev)
	hi := min(n.log.lastIndex(), prev+n.maxEntries)
	n.send(Message{
		Type:    MsgApp,
		To:      to,
		Index:   prev,
		LogTerm: prevTerm,
		Entries: n.log.slice(pr.next, hi+1),
		Commit:  n.log.committed,
	})
}

func (n *Node) send(m Message) {
	m.From = n.id
	if m.Term == 0 {
		m.Term = n.term
	}
	n.msgs = append(n.msgs, m)
}

// --- Ready / Advance -----------------------------------------------------

func (n *Node) hardState() HardState {
	return HardState{Term: n.term, Vote: n.vote, Commit: n.log.committed}
}

// HasReady reports whether Ready would return any work.
func (n *Node) HasReady() bool {
	return n.hardState() != n.stableHS ||
		n.log.unstable <= n.log.lastIndex() ||
		len(n.msgs) > 0 ||
		n.log.committed > n.log.applied
}

// Ready returns the pending work. The application must process it and call
// Advance before giving the node any other input.
func (n *Node) Ready() Ready {
	rd := Ready{
		Entries:          n.log.unstableEntries(),
		Messages:         n.msgs,
		CommittedEntries: n.log.nextCommitted(),
	}
	if hs := n.hardState(); hs != n.stableHS {
		rd.HardState = &hs
	}
	n.msgs = nil
	return rd
}

// Advance tells the node that rd has been persisted, sent and applied.
func (n *Node) Advance(rd Ready) {
	if rd.HardState != nil {
		n.stableHS = *rd.HardState
	}
	if k := len(rd.Entries); k > 0 {
		n.log.stableTo(rd.Entries[k-1].Index)
	}
	if k := len(rd.CommittedEntries); k > 0 {
		n.log.appliedTo(rd.CommittedEntries[k-1].Index)
	}
}
