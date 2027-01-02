package sim

import (
	"fmt"
	"slices"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/kv"
	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/raft"
)

const patience = 2000 // ticks; generous, elections take ~10-30

func newCluster(t *testing.T, opts Options) *Cluster {
	t.Helper()
	if opts.Network.MaxDelay == 0 {
		opts.Network = NetworkConfig{MinDelay: 1, MaxDelay: 2}
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func runUntil(t *testing.T, c *Cluster, what string, cond func() bool) {
	t.Helper()
	ok, err := c.RunUntil(patience, cond)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		for _, id := range c.IDs() { // leave the cluster state in the failure log
			if s, up := c.Status(id); up {
				t.Logf("node %d: %+v", id, s)
			} else {
				t.Logf("node %d: down", id)
			}
		}
		t.Fatalf("t=%d: timed out waiting for %s", c.Now(), what)
	}
}

func run(t *testing.T, c *Cluster, ticks int) {
	t.Helper()
	if err := c.Run(ticks); err != nil {
		t.Fatal(err)
	}
}

func waitLeader(t *testing.T, c *Cluster) raft.NodeID {
	t.Helper()
	runUntil(t, c, "a leader", func() bool { return c.Leader() != raft.None })
	return c.Leader()
}

// commit proposes cmd and waits until the given nodes (default: all) have
// applied it. A proposal can be lost when its leader is deposed before the
// entry commits, which Raft permits, so like a real client the helper
// retries; commands are idempotent, so a duplicate is harmless.
func commit(t *testing.T, c *Cluster, cmd kv.Command, on ...raft.NodeID) {
	t.Helper()
	if len(on) == 0 {
		on = c.IDs()
	}
	applied := func() bool {
		for _, id := range on {
			v, ok := c.KV(id)[cmd.Key]
			if !c.IsUp(id) || ok != (cmd.Op == kv.OpPut) || v != cmd.Value {
				return false
			}
		}
		return true
	}
	const retryEvery = 100
	for attempt := 0; attempt*retryEvery < patience; attempt++ {
		if applied() {
			return
		}
		c.Propose(cmd) // ErrNoLeader just means "try again later"
		if ok, err := c.RunUntil(retryEvery, applied); err != nil {
			t.Fatal(err)
		} else if ok {
			return
		}
	}
	t.Fatalf("t=%d: %s %s never applied on %v", c.Now(), cmd.Op, cmd.Key, on)
}

func others(c *Cluster, exclude ...raft.NodeID) []raft.NodeID {
	var out []raft.NodeID
	for _, id := range c.IDs() {
		if !slices.Contains(exclude, id) {
			out = append(out, id)
		}
	}
	return out
}

func assertValue(t *testing.T, c *Cluster, key, want string, present bool) {
	t.Helper()
	for _, id := range c.IDs() {
		got, ok := c.KV(id)[key]
		if ok != present || (present && got != want) {
			t.Errorf("node %d: %s = (%q, %v), want (%q, %v)", id, key, got, ok, want, present)
		}
	}
}

func TestElectsOneLeader(t *testing.T) {
	for _, pv := range []bool{false, true} {
		t.Run(fmt.Sprintf("prevote=%v", pv), func(t *testing.T) {
			c := newCluster(t, Options{Nodes: 5, Seed: 1, PreVote: pv, CheckQuorum: pv})
			lead := waitLeader(t, c)
			run(t, c, 100) // a stable cluster keeps its leader
			if got := c.Leader(); got != lead {
				t.Fatalf("leader changed from %d to %d without faults", lead, got)
			}
			ls, _ := c.Status(lead)
			for _, id := range c.IDs() {
				if s, _ := c.Status(id); s.Lead != lead || s.Term != ls.Term {
					t.Errorf("node %d follows %d at term %d", id, s.Lead, s.Term)
				}
			}
		})
	}
}

func TestReplicatesCommandsToEveryNode(t *testing.T) {
	c := newCluster(t, Options{Nodes: 3, Seed: 2})
	for i := range 20 {
		commit(t, c, kv.Put(fmt.Sprintf("k%d", i), fmt.Sprint(i)))
	}
	commit(t, c, kv.Delete("k0"))
	runUntil(t, c, "convergence", c.Converged)
	if !c.SameState() {
		t.Fatal("replicas diverged")
	}
	assertValue(t, c, "k19", "19", true)
	assertValue(t, c, "k0", "", false)
}

// TestLeaderInMinorityPartition is the classic split-brain scenario: the old
// leader is cut off with one follower, the majority elects a new leader, and
// writes accepted by the old leader are never committed and are discarded
// once the partition heals.
func TestLeaderInMinorityPartition(t *testing.T) {
	c := newCluster(t, Options{Nodes: 5, Seed: 3, PreVote: true, CheckQuorum: true})
	commit(t, c, kv.Put("before", "1"))
	old := c.Leader()
	oldStatus, _ := c.Status(old)
	minority := []raft.NodeID{old, others(c, old)[0]}
	majority := others(c, minority...)
	c.Partition(minority, majority)

	lostIdx, err := c.ProposeTo(old, kv.Put("lost", "x"))
	if err != nil {
		t.Fatal(err)
	}

	runUntil(t, c, "a new leader in the majority", func() bool {
		l := c.Leader()
		return slices.Contains(majority, l)
	})
	commit(t, c, kv.Put("after", "2"), majority...)

	// CheckQuorum: the isolated leader notices and steps down.
	runUntil(t, c, "the old leader to step down", func() bool {
		s, _ := c.Status(old)
		return s.Role != raft.Leader
	})
	if s, _ := c.Status(old); s.Commit >= lostIdx {
		t.Fatalf("minority committed index %d (commit %d)", lostIdx, s.Commit)
	}
	if s, _ := c.Status(old); s.Term != oldStatus.Term {
		t.Fatalf("minority node's term moved to %d; Pre-Vote should keep it at %d", s.Term, oldStatus.Term)
	}

	c.Heal()
	runUntil(t, c, "convergence after heal", c.Converged)
	if !c.SameState() {
		t.Fatal("replicas diverged")
	}
	assertValue(t, c, "before", "1", true)
	assertValue(t, c, "after", "2", true)
	assertValue(t, c, "lost", "", false)
}

// TestPartitionedLeaderWithoutCheckQuorum shows the failure CheckQuorum
// prevents: the old leader keeps believing it leads its (older) term.
func TestPartitionedLeaderWithoutCheckQuorum(t *testing.T) {
	c := newCluster(t, Options{Nodes: 3, Seed: 4})
	old := waitLeader(t, c)
	c.Partition([]raft.NodeID{old}, others(c, old))
	runUntil(t, c, "a second leader", func() bool { return c.Leader() != old && c.Leader() != raft.None })
	run(t, c, 200)
	if s, _ := c.Status(old); s.Role != raft.Leader {
		t.Fatalf("expected the isolated node to still think it leads, it is %s", s.Role)
	}
	c.Heal()
	runUntil(t, c, "convergence", c.Converged)
	if s, _ := c.Status(old); s.Role == raft.Leader {
		t.Fatal("stale leader survived a heal")
	}
}

func TestLeaderCrashPreservesCommittedEntries(t *testing.T) {
	c := newCluster(t, Options{Nodes: 5, Seed: 5})
	for i := range 5 {
		commit(t, c, kv.Put(fmt.Sprint(i), "v"))
	}
	old := c.Leader()
	c.Crash(old)
	runUntil(t, c, "a new leader", func() bool { l := c.Leader(); return l != raft.None && l != old })
	commit(t, c, kv.Put("new", "v"), others(c, old)...)
	if err := c.Restart(old); err != nil {
		t.Fatal(err)
	}
	runUntil(t, c, "convergence", c.Converged)
	if !c.SameState() {
		t.Fatal("replicas diverged")
	}
	for i := range 5 {
		assertValue(t, c, fmt.Sprint(i), "v", true)
	}
	assertValue(t, c, "new", "v", true)
}

func TestWholeClusterRestart(t *testing.T) {
	c := newCluster(t, Options{Nodes: 3, Seed: 6})
	commit(t, c, kv.Put("durable", "yes"))
	for _, id := range c.IDs() {
		c.Crash(id)
	}
	for _, id := range c.IDs() {
		if err := c.Restart(id); err != nil {
			t.Fatal(err)
		}
	}
	runUntil(t, c, "convergence", c.Converged)
	assertValue(t, c, "durable", "yes", true)
}

// TestLaggingFollowerCatchesUp makes a follower miss hundreds of entries, so
// the leader has to walk it back and stream the log in batches.
func TestLaggingFollowerCatchesUp(t *testing.T) {
	c := newCluster(t, Options{Nodes: 3, Seed: 7})
	lead := waitLeader(t, c)
	lagger := others(c, lead)[0]
	c.Partition([]raft.NodeID{lagger}, others(c, lagger))
	for i := range 300 {
		if _, err := c.ProposeTo(lead, kv.Put(fmt.Sprintf("k%03d", i), "v")); err != nil {
			t.Fatal(err)
		}
	}
	run(t, c, 20)
	c.Heal()
	runUntil(t, c, "convergence", c.Converged)
	if !c.SameState() || len(c.KV(lagger)) != 300 {
		t.Fatalf("lagging follower has %d keys, want 300", len(c.KV(lagger)))
	}
}

// TestPreVotePreventsDisruption: a follower isolated for a long time must not
// bump the term and depose a healthy leader when it comes back.
func TestPreVotePreventsDisruption(t *testing.T) {
	cases := []struct {
		preVote      bool
		wantDisrupts bool
	}{{preVote: false, wantDisrupts: true}, {preVote: true, wantDisrupts: false}}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("prevote=%v", tc.preVote), func(t *testing.T) {
			c := newCluster(t, Options{Nodes: 3, Seed: 8, PreVote: tc.preVote})
			lead := waitLeader(t, c)
			before, _ := c.Status(lead)
			loner := others(c, lead)[0]
			c.Partition([]raft.NodeID{loner}, others(c, loner))
			run(t, c, 300)
			c.Heal()
			runUntil(t, c, "convergence", c.Converged)
			after, _ := c.Status(c.Leader())
			if disrupted := after.Term != before.Term; disrupted != tc.wantDisrupts {
				t.Fatalf("term %d -> %d; disrupted=%v, want %v", before.Term, after.Term, disrupted, tc.wantDisrupts)
			}
		})
	}
}

// TestAsymmetricPartition: the leader can still send but hears nothing back.
// Followers keep receiving heartbeats, so only CheckQuorum can get the
// cluster out of this state.
func TestAsymmetricPartition(t *testing.T) {
	c := newCluster(t, Options{Nodes: 3, Seed: 9, PreVote: true, CheckQuorum: true})
	old := waitLeader(t, c)
	for _, id := range others(c, old) {
		c.Network().Cut(id, old)
	}
	runUntil(t, c, "a different leader", func() bool { l := c.Leader(); return l != raft.None && l != old })
	commit(t, c, kv.Put("k", "v"), others(c, old)...)
}

func TestSafetyViolationIsDetected(t *testing.T) {
	ch := NewChecker()
	if err := ch.Applied(1, 1, raft.Entry{Index: 1, Term: 1, Data: []byte("a")}); err != nil {
		t.Fatal(err)
	}
	err := ch.Applied(2, 1, raft.Entry{Index: 1, Term: 1, Data: []byte("b")})
	if err == nil {
		t.Fatal("divergent apply was not detected")
	}
	err = ch.Observe(map[raft.NodeID]raft.Status{
		1: {Role: raft.Leader, Term: 3}, 2: {Role: raft.Leader, Term: 3},
	}, nil)
	if err == nil {
		t.Fatal("two leaders in one term were not detected")
	}
	// Entry 1 was applied by a node in term 1, so a leader of term 4 must hold it.
	err = ch.Observe(map[raft.NodeID]raft.Status{3: {Role: raft.Leader, Term: 4}}, map[raft.NodeID][]raft.Entry{3: nil})
	if err == nil {
		t.Fatal("leader missing a committed entry was not detected")
	}
	err = logMatching(map[raft.NodeID][]raft.Entry{
		1: {{Index: 1, Term: 1}, {Index: 2, Term: 2}},
		2: {{Index: 1, Term: 9}, {Index: 2, Term: 2}},
	})
	if err == nil {
		t.Fatal("log matching violation was not detected")
	}
}

func TestSimulationIsDeterministic(t *testing.T) {
	trace := func() (NetworkStats, map[string]string, uint64) {
		c := newCluster(t, Options{Nodes: 5, Seed: 42, Network: NetworkConfig{MinDelay: 1, MaxDelay: 4, DropRate: 0.1}})
		for i := range 10 {
			commit(t, c, kv.Put(fmt.Sprint(i), "v"))
		}
		return c.Network().Stats(), c.KV(c.Leader()), c.Now()
	}
	s1, kv1, t1 := trace()
	s2, kv2, t2 := trace()
	if s1 != s2 || t1 != t2 || fmt.Sprint(kv1) != fmt.Sprint(kv2) {
		t.Fatalf("two runs with the same seed differed: %+v@%d vs %+v@%d", s1, t1, s2, t2)
	}
}
