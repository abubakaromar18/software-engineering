package sim

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand"
	"slices"

	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/kv"
	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/raft"
)

// Options configures a simulated cluster.
type Options struct {
	Nodes         int
	Seed          int64
	ElectionTick  int
	HeartbeatTick int
	PreVote       bool
	CheckQuorum   bool
	Network       NetworkConfig
	Logger        *slog.Logger
}

// ErrNoLeader is returned by Propose when no single leader is known.
var ErrNoLeader = errors.New("sim: no leader")

// replica is everything that lives on one simulated machine.
type replica struct {
	node    *raft.Node // nil while crashed
	storage *raft.MemoryStorage
	sm      *kv.Store
}

// Cluster is a group of Raft nodes wired to a simulated network. Each call
// to Tick advances logical time by one unit for every live node.
type Cluster struct {
	opts     Options
	rng      *rand.Rand
	net      *Network
	ids      []raft.NodeID
	replicas map[raft.NodeID]*replica
	checker  *Checker
	now      uint64
}

// New starts a cluster of opts.Nodes fresh nodes with IDs 1..Nodes.
func New(opts Options) (*Cluster, error) {
	if opts.Nodes < 1 {
		return nil, fmt.Errorf("sim: need at least one node, got %d", opts.Nodes)
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	rng := rand.New(rand.NewSource(opts.Seed))
	net, err := NewNetwork(opts.Network, rng)
	if err != nil {
		return nil, err
	}
	c := &Cluster{opts: opts, rng: rng, net: net, replicas: map[raft.NodeID]*replica{}, checker: NewChecker()}
	for i := 1; i <= opts.Nodes; i++ {
		c.ids = append(c.ids, raft.NodeID(i))
	}
	for _, id := range c.ids {
		c.replicas[id] = &replica{storage: raft.NewMemoryStorage()}
		if err := c.start(id); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Cluster) start(id raft.NodeID) error {
	r := c.replicas[id]
	n, err := raft.NewNode(raft.Config{
		ID:            id,
		Peers:         c.ids,
		Storage:       r.storage,
		ElectionTick:  c.opts.ElectionTick,
		HeartbeatTick: c.opts.HeartbeatTick,
		PreVote:       c.opts.PreVote,
		CheckQuorum:   c.opts.CheckQuorum,
		Seed:          c.rng.Int63(),
		Logger:        c.opts.Logger,
	})
	if err != nil {
		return fmt.Errorf("sim: starting node %d: %w", id, err)
	}
	r.node = n
	// The state machine is volatile; it is rebuilt by re-applying the log.
	r.sm = kv.New()
	c.checker.Restarted(id)
	return nil
}

// IDs lists the node IDs in ascending order.
func (c *Cluster) IDs() []raft.NodeID { return slices.Clone(c.ids) }

// Now is the current logical time.
func (c *Cluster) Now() uint64 { return c.now }

// Network exposes the simulated network for fault injection.
func (c *Cluster) Network() *Network { return c.net }

// Checker exposes the safety checker.
func (c *Cluster) Checker() *Checker { return c.checker }

// Partition splits the cluster into isolated groups.
func (c *Cluster) Partition(groups ...[]raft.NodeID) { c.net.Partition(c.ids, groups...) }

// Heal reconnects every node.
func (c *Cluster) Heal() { c.net.Heal() }

// Tick advances time by one unit: due messages are delivered, every live
// node ticks, each node's Ready is processed, and the safety checker runs.
func (c *Cluster) Tick() error {
	c.now++
	for _, m := range c.net.Due(c.now) {
		if r := c.replicas[m.To]; r != nil && r.node != nil {
			r.node.Step(m)
			if err := c.process(m.To); err != nil {
				return err
			}
		}
	}
	for _, id := range c.ids {
		if r := c.replicas[id]; r.node != nil {
			r.node.Tick()
			if err := c.process(id); err != nil {
				return err
			}
		}
	}
	return c.check()
}

// process carries out a node's Ready in the order the raft package requires.
func (c *Cluster) process(id raft.NodeID) error {
	r := c.replicas[id]
	for r.node.HasReady() {
		rd := r.node.Ready()
		if err := r.storage.Save(rd.HardState, rd.Entries); err != nil {
			return fmt.Errorf("sim: node %d persisting: %w", id, err)
		}
		for _, m := range rd.Messages {
			c.net.Send(c.now, m)
		}
		term := r.node.Status().Term
		for _, e := range rd.CommittedEntries {
			if err := c.checker.Applied(id, term, e); err != nil {
				return err
			}
			if err := r.sm.Apply(e.Index, e.Data); err != nil {
				return fmt.Errorf("sim: node %d applying %d: %w", id, e.Index, err)
			}
		}
		r.node.Advance(rd)
	}
	return nil
}

func (c *Cluster) check() error {
	statuses := map[raft.NodeID]raft.Status{}
	logs := map[raft.NodeID][]raft.Entry{}
	for _, id := range c.ids {
		r := c.replicas[id]
		// Crashed nodes still have a disk, and their logs must still match.
		logs[id] = r.storage.Entries()
		if r.node != nil {
			statuses[id] = r.node.Status()
		}
	}
	return c.checker.Observe(statuses, logs)
}

// Run advances time by n ticks.
func (c *Cluster) Run(n int) error {
	for range n {
		if err := c.Tick(); err != nil {
			return err
		}
	}
	return nil
}

// RunUntil ticks until cond holds or max ticks pass, reporting which.
func (c *Cluster) RunUntil(max int, cond func() bool) (bool, error) {
	for range max {
		if cond() {
			return true, nil
		}
		if err := c.Tick(); err != nil {
			return false, err
		}
	}
	return cond(), nil
}

// Leader returns the live leader with the highest term, or raft.None if
// there is none. A deposed leader in a minority partition may still think it
// leads an older term; it is not returned.
func (c *Cluster) Leader() raft.NodeID {
	best, bestTerm := raft.None, uint64(0)
	for _, id := range c.ids {
		if s, ok := c.Status(id); ok && s.Role == raft.Leader && s.Term >= bestTerm {
			best, bestTerm = id, s.Term
		}
	}
	return best
}

// Status returns a live node's status.
func (c *Cluster) Status(id raft.NodeID) (raft.Status, bool) {
	r := c.replicas[id]
	if r == nil || r.node == nil {
		return raft.Status{}, false
	}
	return r.node.Status(), true
}

// Propose submits cmd through the current leader.
func (c *Cluster) Propose(cmd kv.Command) (raft.NodeID, uint64, error) {
	lead := c.Leader()
	if lead == raft.None {
		return raft.None, 0, ErrNoLeader
	}
	idx, err := c.ProposeTo(lead, cmd)
	return lead, idx, err
}

// ProposeTo submits cmd to a specific node, which must think it is leader.
func (c *Cluster) ProposeTo(id raft.NodeID, cmd kv.Command) (uint64, error) {
	r := c.replicas[id]
	if r == nil || r.node == nil {
		return 0, fmt.Errorf("sim: node %d is down", id)
	}
	data, err := cmd.Encode()
	if err != nil {
		return 0, err
	}
	idx, _, err := r.node.Propose(data)
	if err != nil {
		return 0, err
	}
	return idx, c.process(id)
}

// Crash stops a node. Its storage survives; anything not yet persisted and
// all in-memory state is lost.
func (c *Cluster) Crash(id raft.NodeID) { c.replicas[id].node = nil }

// Restart brings a crashed node back from its storage.
func (c *Cluster) Restart(id raft.NodeID) error {
	if c.replicas[id].node != nil {
		return fmt.Errorf("sim: node %d is already running", id)
	}
	return c.start(id)
}

// IsUp reports whether a node is running.
func (c *Cluster) IsUp(id raft.NodeID) bool { return c.replicas[id].node != nil }

// KV returns a copy of a live node's state machine.
func (c *Cluster) KV(id raft.NodeID) map[string]string {
	if r := c.replicas[id]; r.sm != nil {
		return r.sm.Snapshot()
	}
	return nil
}

// Converged reports whether every node is up and all have applied the same
// index, with no uncommitted tail left on the leader.
func (c *Cluster) Converged() bool {
	lead := c.Leader()
	if lead == raft.None {
		return false
	}
	ls, _ := c.Status(lead)
	if ls.Commit != ls.LastIndex {
		return false
	}
	for _, id := range c.ids {
		s, ok := c.Status(id)
		if !ok || s.Applied != ls.Commit || s.Term != ls.Term {
			return false
		}
	}
	return true
}

// SameState reports whether every live replica holds an identical map.
func (c *Cluster) SameState() bool {
	var ref map[string]string
	for _, id := range c.ids {
		if !c.IsUp(id) {
			continue
		}
		if m := c.KV(id); ref == nil {
			ref = m
		} else if !maps.Equal(ref, m) {
			return false
		}
	}
	return true
}

// sortedIDs returns the keys of m in ascending order.
func sortedIDs[V any](m map[raft.NodeID]V) []raft.NodeID {
	return slices.Sorted(maps.Keys(m))
}
