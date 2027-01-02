package raft

import (
	"errors"
	"testing"
)

// newTestNode builds a node with a fixed seed and optional pre-loaded state.
func newTestNode(t *testing.T, id NodeID, peers []NodeID, hs HardState, log []Entry, mod func(*Config)) *Node {
	t.Helper()
	st := NewMemoryStorage()
	if err := st.Save(&hs, log); err != nil {
		t.Fatal(err)
	}
	cfg := Config{ID: id, Peers: peers, Storage: st, ElectionTick: 10, Seed: int64(id)}
	if mod != nil {
		mod(&cfg)
	}
	n, err := NewNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// drain processes the node's Ready and returns the outgoing messages.
func drain(n *Node) []Message {
	rd := n.Ready()
	n.Advance(rd)
	return rd.Messages
}

// tickUntil ticks until the node leaves its current role.
func tickUntil(t *testing.T, n *Node, role Role) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if n.role == role {
			return
		}
		n.Tick()
	}
	t.Fatalf("node %d never became %s (is %s)", n.id, role, n.role)
}

func only(t *testing.T, msgs []Message, typ MsgType) []Message {
	t.Helper()
	var out []Message
	for _, m := range msgs {
		if m.Type == typ {
			out = append(out, m)
		}
	}
	return out
}

var three = []NodeID{1, 2, 3}

func TestConfigValidation(t *testing.T) {
	st := NewMemoryStorage()
	bad := []Config{
		{ID: 0, Peers: []NodeID{1}, Storage: st},
		{ID: 1, Peers: []NodeID{2, 3}, Storage: st},
		{ID: 1, Peers: []NodeID{1, 1}, Storage: st},
		{ID: 1, Peers: []NodeID{1}},
		{ID: 1, Peers: []NodeID{1}, Storage: st, ElectionTick: 2, HeartbeatTick: 2},
	}
	for i, cfg := range bad {
		if _, err := NewNode(cfg); err == nil {
			t.Errorf("config %d: expected an error", i)
		}
	}
}

func TestSingleNodeElectsItselfAndCommits(t *testing.T) {
	n := newTestNode(t, 1, []NodeID{1}, HardState{}, nil, nil)
	tickUntil(t, n, Leader)
	if n.term != 1 {
		t.Fatalf("term = %d, want 1", n.term)
	}
	idx, term, err := n.Propose([]byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	rd := n.Ready()
	if rd.HardState == nil || rd.HardState.Commit != idx || rd.HardState.Vote != 1 {
		t.Fatalf("hard state = %+v, want commit %d and vote 1", rd.HardState, idx)
	}
	last := rd.CommittedEntries[len(rd.CommittedEntries)-1]
	if last.Index != idx || last.Term != term || string(last.Data) != "x" {
		t.Fatalf("last committed = %+v", last)
	}
	n.Advance(rd)
	if n.HasReady() {
		t.Fatal("node still has work after Advance")
	}
}

func TestProposeOnFollowerFails(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{}, nil, nil)
	if _, _, err := n.Propose([]byte("x")); !errors.Is(err, ErrNotLeader) {
		t.Fatalf("err = %v, want ErrNotLeader", err)
	}
}

func TestCandidateRequestsVotesWithLastLogPosition(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 2}, ents(1, 2), nil)
	tickUntil(t, n, Candidate)
	votes := only(t, drain(n), MsgVote)
	if len(votes) != 2 {
		t.Fatalf("sent %d vote requests, want 2", len(votes))
	}
	for _, m := range votes {
		if m.Term != 3 || m.Index != 2 || m.LogTerm != 2 {
			t.Errorf("vote request %v, want term 3 index 2 logTerm 2", m)
		}
	}
	if n.vote != 1 {
		t.Errorf("candidate did not vote for itself")
	}
}

func TestVoteGranting(t *testing.T) {
	cases := []struct {
		name      string
		hs        HardState
		log       []Entry
		req       Message
		wantGrant bool
	}{
		{"fresh voter grants", HardState{Term: 1}, ents(1),
			Message{Type: MsgVote, From: 2, To: 1, Term: 2, Index: 1, LogTerm: 1}, true},
		{"stale term rejected", HardState{Term: 5}, ents(1),
			Message{Type: MsgVote, From: 2, To: 1, Term: 4, Index: 9, LogTerm: 4}, false},
		{"less up-to-date log rejected", HardState{Term: 2}, ents(1, 2),
			Message{Type: MsgVote, From: 2, To: 1, Term: 3, Index: 5, LogTerm: 1}, false},
		{"already voted for another", HardState{Term: 3, Vote: 3}, ents(1),
			Message{Type: MsgVote, From: 2, To: 1, Term: 3, Index: 1, LogTerm: 1}, false},
		{"repeat vote for same candidate", HardState{Term: 3, Vote: 2}, ents(1),
			Message{Type: MsgVote, From: 2, To: 1, Term: 3, Index: 1, LogTerm: 1}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := newTestNode(t, 1, three, tc.hs, tc.log, nil)
			n.Step(tc.req)
			rd := n.Ready()
			resp := only(t, rd.Messages, MsgVoteResp)
			if len(resp) != 1 {
				t.Fatalf("got %d responses", len(resp))
			}
			if granted := !resp[0].Reject; granted != tc.wantGrant {
				t.Fatalf("granted = %v, want %v", granted, tc.wantGrant)
			}
			// The vote must be in the same Ready as the response so it is
			// persisted before the response leaves.
			if tc.wantGrant && (rd.HardState == nil && n.stableHS.Vote != tc.req.From) {
				t.Fatal("granted vote not persisted before sending")
			}
		})
	}
}

// elect drives node 1 to leadership in a three-node cluster by delivering
// granted votes directly.
func elect(t *testing.T, n *Node) {
	t.Helper()
	tickUntil(t, n, Candidate)
	drain(n)
	n.Step(Message{Type: MsgVoteResp, From: 2, To: n.id, Term: n.term})
	if n.role != Leader {
		t.Fatalf("role = %s after majority of votes", n.role)
	}
}

func TestLeaderAppendsNoopAndReplicates(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{}, nil, nil)
	elect(t, n)
	apps := only(t, drain(n), MsgApp)
	if len(apps) != 2 {
		t.Fatalf("leader sent %d appends, want 2", len(apps))
	}
	if e := apps[0].Entries; len(e) != 1 || e[0].Index != 1 || e[0].Term != n.term || len(e[0].Data) != 0 {
		t.Fatalf("first append carries %+v, want a no-op at index 1", e)
	}
}

// TestLeaderOnlyCommitsCurrentTermByCounting is the Figure 8 rule: an entry
// from an earlier term that sits on a majority is still not committed until
// an entry of the leader's own term is.
func TestLeaderOnlyCommitsCurrentTermByCounting(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 3}, ents(1, 2), nil)
	elect(t, n) // term 4, no-op at index 3
	drain(n)
	n.Step(Message{Type: MsgAppResp, From: 2, To: 1, Term: 4, Index: 2})
	if n.log.committed != 0 {
		t.Fatalf("committed %d from a previous term by counting replicas", n.log.committed)
	}
	n.Step(Message{Type: MsgAppResp, From: 2, To: 1, Term: 4, Index: 3})
	if n.log.committed != 3 {
		t.Fatalf("commit = %d, want 3 once the current-term no-op is on a majority", n.log.committed)
	}
}

func TestLeaderStepsDownOnHigherTerm(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{}, nil, nil)
	elect(t, n)
	n.Step(Message{Type: MsgAppResp, From: 3, To: 1, Term: n.term + 5, Reject: true})
	if n.role != Follower || n.term != 6 {
		t.Fatalf("role %s term %d, want follower at term 6", n.role, n.term)
	}
}

func TestFollowerRejectsMismatchWithHint(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 3}, ents(1, 2, 2, 2), nil)
	n.Step(Message{Type: MsgApp, From: 2, To: 1, Term: 4, Index: 4, LogTerm: 3})
	resp := only(t, drain(n), MsgAppResp)
	if len(resp) != 1 || !resp[0].Reject || resp[0].RejectHint != 2 || resp[0].LogTerm != 2 {
		t.Fatalf("response %+v, want reject with hint index 2 term 2", resp)
	}
	if n.lead != 2 || n.term != 4 {
		t.Fatalf("follower did not adopt leader 2 at term 4")
	}
}

func TestLeaderBacksUpUsingHint(t *testing.T) {
	// Leader log: terms 1 1 1 4 4 4 (indexes 1-6), elected in term 5.
	n := newTestNode(t, 1, three, HardState{Term: 4}, ents(1, 1, 1, 4, 4, 4), nil)
	elect(t, n)
	drain(n)
	pr := n.prs[2]
	if pr.next != 7 {
		t.Fatalf("next = %d, want 7", pr.next)
	}
	// Follower has terms 1 1 1 2 2 2 2: conflicts at prev=6 with term 2
	// starting at index 4. The leader holds no term-2 entries, so it jumps
	// straight to the hint instead of walking back one index at a time.
	n.Step(Message{Type: MsgAppResp, From: 2, To: 1, Term: 5, Index: 6, Reject: true, RejectHint: 4, LogTerm: 2})
	if pr.next != 4 {
		t.Fatalf("next = %d after hint, want 4", pr.next)
	}
	// A duplicate of the same rejection is stale now and must be ignored.
	n.Step(Message{Type: MsgAppResp, From: 2, To: 1, Term: 5, Index: 6, Reject: true, RejectHint: 4, LogTerm: 2})
	if pr.next != 4 {
		t.Fatalf("stale rejection moved next to %d", pr.next)
	}
}

func TestStaleLeaderIsToldNewTerm(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 7}, nil, nil)
	n.Step(Message{Type: MsgApp, From: 2, To: 1, Term: 3})
	resp := only(t, drain(n), MsgAppResp)
	if len(resp) != 1 || resp[0].Term != 7 {
		t.Fatalf("response %+v, want our term 7", resp)
	}
}

func TestPreVoteDoesNotBumpTerm(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 2}, nil, func(c *Config) { c.PreVote = true })
	tickUntil(t, n, PreCandidate)
	if n.term != 2 {
		t.Fatalf("pre-candidate changed term to %d", n.term)
	}
	pre := only(t, drain(n), MsgPreVote)
	if len(pre) != 2 || pre[0].Term != 3 {
		t.Fatalf("pre-votes %+v, want two at term 3", pre)
	}
	n.Step(Message{Type: MsgPreVoteResp, From: 2, To: 1, Term: 3})
	if n.role != Candidate || n.term != 3 {
		t.Fatalf("role %s term %d after winning pre-vote, want candidate at 3", n.role, n.term)
	}
}

func TestPreVoteRejectedWhileLeaderAlive(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 2}, nil, func(c *Config) { c.PreVote = true })
	n.Step(Message{Type: MsgApp, From: 2, To: 1, Term: 2})
	drain(n)
	n.Step(Message{Type: MsgPreVote, From: 3, To: 1, Term: 3})
	resp := only(t, drain(n), MsgPreVoteResp)
	if len(resp) != 1 || !resp[0].Reject {
		t.Fatalf("pre-vote granted despite a live leader: %+v", resp)
	}
	if n.term != 2 {
		t.Fatalf("pre-vote changed term to %d", n.term)
	}
}

func TestCheckQuorumStepsDownIsolatedLeader(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{}, nil, func(c *Config) { c.CheckQuorum = true })
	elect(t, n)
	for i := 0; i < 2*n.electionTimeout && n.role == Leader; i++ {
		n.Tick()
	}
	if n.role != Follower {
		t.Fatal("leader without contact to a quorum did not step down")
	}
}

func TestCheckQuorumIgnoresVotesDuringLease(t *testing.T) {
	n := newTestNode(t, 1, three, HardState{Term: 2}, nil, func(c *Config) { c.CheckQuorum = true })
	n.Step(Message{Type: MsgApp, From: 2, To: 1, Term: 2})
	drain(n)
	n.Step(Message{Type: MsgVote, From: 3, To: 1, Term: 9})
	if n.term != 2 || len(drain(n)) != 0 {
		t.Fatalf("vote request during lease disturbed the follower (term %d)", n.term)
	}
}

func TestRestartRestoresPersistentState(t *testing.T) {
	st := NewMemoryStorage()
	cfg := Config{ID: 1, Peers: []NodeID{1}, Storage: st, Seed: 1}
	n, err := NewNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tickUntil(t, n, Leader)
	n.Propose([]byte("a"))
	rd := n.Ready()
	if err := st.Save(rd.HardState, rd.Entries); err != nil {
		t.Fatal(err)
	}
	n.Advance(rd)

	restarted, err := NewNode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := restarted.Status()
	if s.Role != Follower || s.Term != 1 || s.Vote != 1 || s.LastIndex != 2 || s.Commit != 2 || s.Applied != 0 {
		t.Fatalf("restarted status %+v", s)
	}
	if got := restarted.Ready().CommittedEntries; len(got) != 2 || string(got[1].Data) != "a" {
		t.Fatalf("restarted node does not re-apply its committed log: %+v", got)
	}
}
