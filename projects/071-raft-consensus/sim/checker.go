package sim

import (
	"bytes"
	"fmt"

	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/raft"
)

// Checker verifies the safety properties of Figure 3 of the Raft paper as
// the simulation runs. It only ever looks at what nodes persisted and
// applied, never at protocol internals, so it checks the guarantees the
// application relies on rather than the implementation's own bookkeeping.
type Checker struct {
	// leaders records which node led each term (Election Safety).
	leaders map[uint64]raft.NodeID
	// committed records the entry applied at each index by any node
	// (State Machine Safety and Leader Completeness).
	committed map[uint64]committedEntry
	// lastApplied is per incarnation: it restarts at 0 after a crash.
	lastApplied map[raft.NodeID]uint64
	// lastTerm is per node across crashes, because the term is persistent.
	lastTerm map[raft.NodeID]uint64
}

// NewChecker returns an empty checker.
func NewChecker() *Checker {
	return &Checker{
		leaders:     map[uint64]raft.NodeID{},
		committed:   map[uint64]committedEntry{},
		lastApplied: map[raft.NodeID]uint64{},
		lastTerm:    map[raft.NodeID]uint64{},
	}
}

// committedEntry is an applied entry plus an upper bound on the term in
// which it was committed: the applying node's term when it first applied it.
// An entry of term 3 may be committed in term 7 (via that leader's no-op),
// so the entry's own term is not the right bound.
type committedEntry struct {
	raft.Entry
	committedBy uint64
}

// Violation is a broken safety property.
type Violation struct {
	Property string
	Detail   string
}

func (v *Violation) Error() string {
	return fmt.Sprintf("raft safety violated: %s: %s", v.Property, v.Detail)
}

func violation(prop, format string, args ...any) error {
	return &Violation{Property: prop, Detail: fmt.Sprintf(format, args...)}
}

// Restarted forgets what a node applied in its previous life.
func (c *Checker) Restarted(id raft.NodeID) { delete(c.lastApplied, id) }

// Applied is called for every entry a node applies; term is the node's
// current term.
func (c *Checker) Applied(id raft.NodeID, term uint64, e raft.Entry) error {
	if want := c.lastApplied[id] + 1; e.Index != want {
		return violation("in-order apply", "node %d applied index %d, expected %d", id, e.Index, want)
	}
	c.lastApplied[id] = e.Index
	if prev, ok := c.committed[e.Index]; ok {
		if prev.Term != e.Term || !bytes.Equal(prev.Data, e.Data) {
			return violation("state machine safety", "node %d applied %s at index %d, another node applied %s",
				id, describe(e), e.Index, describe(prev.Entry))
		}
		return nil
	}
	c.committed[e.Index] = committedEntry{Entry: e, committedBy: term}
	return nil
}

// Observe checks the cluster-wide properties after a tick.
func (c *Checker) Observe(nodes map[raft.NodeID]raft.Status, logs map[raft.NodeID][]raft.Entry) error {
	for id, s := range nodes {
		if s.Term < c.lastTerm[id] {
			return violation("monotonic term", "node %d went from term %d to %d", id, c.lastTerm[id], s.Term)
		}
		c.lastTerm[id] = s.Term
		if s.Role != raft.Leader {
			continue
		}
		if other, ok := c.leaders[s.Term]; ok && other != id {
			return violation("election safety", "nodes %d and %d both led term %d", other, id, s.Term)
		}
		c.leaders[s.Term] = id
		if err := c.leaderCompleteness(id, s.Term, logs[id]); err != nil {
			return err
		}
	}
	return logMatching(logs)
}

// leaderCompleteness: an entry committed in term T is in the log of every
// leader of a term after T. A stale leader of an older term may legitimately
// lack entries committed after it was deposed, so those are skipped.
func (c *Checker) leaderCompleteness(id raft.NodeID, term uint64, log []raft.Entry) error {
	for idx, e := range c.committed {
		if e.committedBy >= term {
			continue
		}
		if idx > uint64(len(log)) || log[idx-1].Term != e.Term {
			return violation("leader completeness", "leader %d of term %d is missing committed entry %d (term %d)",
				id, term, idx, e.Term)
		}
	}
	return nil
}

// logMatching: if two logs have an entry with the same index and term, the
// logs are identical up to that index.
func logMatching(logs map[raft.NodeID][]raft.Entry) error {
	ids := sortedIDs(logs)
	for i, a := range ids {
		for _, b := range ids[i+1:] {
			la, lb := logs[a], logs[b]
			n := min(len(la), len(lb))
			// Find the last position where the terms agree; everything
			// before it must agree too.
			k := n - 1
			for k >= 0 && la[k].Term != lb[k].Term {
				k--
			}
			for j := k; j >= 0; j-- {
				if la[j].Term != lb[j].Term || !bytes.Equal(la[j].Data, lb[j].Data) {
					return violation("log matching", "nodes %d and %d agree at index %d but differ at %d", a, b, k+1, j+1)
				}
			}
		}
	}
	return nil
}

// CommittedCount is the number of distinct indexes applied somewhere.
func (c *Checker) CommittedCount() int { return len(c.committed) }

func describe(e raft.Entry) string {
	if len(e.Data) == 0 {
		return fmt.Sprintf("no-op@t%d", e.Term)
	}
	return fmt.Sprintf("%q@t%d", e.Data, e.Term)
}
