package sim

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/kv"
	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/raft"
)

// chaosSeeds is how many random schedules TestChaos explores. Override with
// RAFT_CHAOS_SEEDS for a longer soak (see `make chaos`).
func chaosSeeds(t *testing.T) int {
	if s := os.Getenv("RAFT_CHAOS_SEEDS"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			t.Fatalf("bad RAFT_CHAOS_SEEDS %q", s)
		}
		return n
	}
	if testing.Short() {
		return 5
	}
	return 30
}

// TestChaos runs many seeded schedules of random partitions, crashes,
// restarts, message loss, duplication and reordering while a client keeps
// writing. The Checker asserts safety on every tick; at the end the faults
// stop and the test asserts liveness: the cluster converges and every
// replica holds the same state, including a final write made after healing.
func TestChaos(t *testing.T) {
	for seed := int64(1); seed <= int64(chaosSeeds(t)); seed++ {
		for _, pv := range []bool{false, true} {
			t.Run(fmt.Sprintf("seed=%d/prevote=%v", seed, pv), func(t *testing.T) {
				t.Parallel()
				runChaos(t, seed, pv)
			})
		}
	}
}

func runChaos(t *testing.T, seed int64, preVote bool) {
	c := newCluster(t, Options{
		Nodes:       5,
		Seed:        seed,
		PreVote:     preVote,
		CheckQuorum: preVote,
		Network:     NetworkConfig{MinDelay: 1, MaxDelay: 4, DropRate: 0.05, DuplicateRate: 0.02},
	})
	faults := rand.New(rand.NewSource(seed * 7919))
	ids := c.IDs()
	writes := 0

	for tick := 0; tick < 3000; tick++ {
		if tick%40 == 0 {
			injectFault(t, c, faults, ids)
		}
		if tick%5 == 0 {
			if _, _, err := c.Propose(kv.Put(fmt.Sprintf("k%d", writes%50), fmt.Sprint(writes))); err == nil {
				writes++
			}
		}
		run(t, c, 1)
	}

	// Stop the chaos and require the system to recover.
	c.Heal()
	for _, id := range ids {
		if !c.IsUp(id) {
			if err := c.Restart(id); err != nil {
				t.Fatal(err)
			}
		}
	}
	commit(t, c, kv.Put("final", "done"))
	runUntil(t, c, "convergence", c.Converged)
	if !c.SameState() {
		t.Fatal("replicas hold different state")
	}
	assertValue(t, c, "final", "done", true)
	if c.Checker().CommittedCount() < 10 {
		t.Fatalf("only %d entries committed in the whole run", c.Checker().CommittedCount())
	}
}

func injectFault(t *testing.T, c *Cluster, r *rand.Rand, ids []raft.NodeID) {
	t.Helper()
	switch r.Intn(6) {
	case 0, 1: // random two-way split
		perm := r.Perm(len(ids))
		cut := 1 + r.Intn(len(ids)-1)
		var a, b []raft.NodeID
		for i, p := range perm {
			if i < cut {
				a = append(a, ids[p])
			} else {
				b = append(b, ids[p])
			}
		}
		c.Partition(a, b)
	case 2:
		c.Heal()
	case 3: // crash someone, keeping a majority of machines running
		down := 0
		for _, id := range ids {
			if !c.IsUp(id) {
				down++
			}
		}
		if id := ids[r.Intn(len(ids))]; c.IsUp(id) && down < len(ids)/2 {
			c.Crash(id)
		}
	case 4: // restart someone
		for _, id := range ids {
			if !c.IsUp(id) {
				if err := c.Restart(id); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
	case 5: // crash the leader specifically
		if l := c.Leader(); l != raft.None {
			c.Crash(l)
			if err := c.Restart(l); err != nil {
				t.Fatal(err)
			}
		}
	}
}
