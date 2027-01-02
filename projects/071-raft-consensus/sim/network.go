// Package sim runs Raft clusters on a deterministic simulated network.
//
// Everything is driven by one seeded random source and a logical clock, so a
// failing seed reproduces the exact same interleaving every time. The network
// can delay, reorder, drop and duplicate messages and can be partitioned
// arbitrarily; the cluster can crash and restart nodes. A Checker verifies
// Raft's safety properties after every tick.
package sim

import (
	"container/heap"
	"fmt"
	"math/rand"

	"github.com/abubakaromar18/software-engineering/projects/071-raft-consensus/raft"
)

// NetworkConfig describes how unreliable the network is.
type NetworkConfig struct {
	// MinDelay and MaxDelay bound message latency in ticks (at least 1).
	// Different delays for messages on the same link reorder them.
	MinDelay, MaxDelay int
	// DropRate is the probability that a message is lost.
	DropRate float64
	// DuplicateRate is the probability that a message is delivered twice.
	DuplicateRate float64
}

func (c NetworkConfig) withDefaults() (NetworkConfig, error) {
	if c.MinDelay == 0 {
		c.MinDelay = 1
	}
	if c.MaxDelay == 0 {
		c.MaxDelay = c.MinDelay
	}
	if c.MinDelay < 1 || c.MaxDelay < c.MinDelay {
		return c, fmt.Errorf("sim: need 1 <= MinDelay <= MaxDelay, got %d and %d", c.MinDelay, c.MaxDelay)
	}
	if c.DropRate < 0 || c.DropRate >= 1 || c.DuplicateRate < 0 || c.DuplicateRate >= 1 {
		return c, fmt.Errorf("sim: rates must be in [0, 1)")
	}
	return c, nil
}

// NetworkStats counts what happened to messages.
type NetworkStats struct {
	Sent, Delivered, Dropped, Duplicated, Blocked int
}

type link struct{ from, to raft.NodeID }

type envelope struct {
	at  uint64
	seq uint64 // tie-breaker that keeps delivery order deterministic
	msg raft.Message
}

// queue is a min-heap of envelopes ordered by delivery time.
type queue []envelope

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	if q[i].at != q[j].at {
		return q[i].at < q[j].at
	}
	return q[i].seq < q[j].seq
}
func (q queue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)   { *q = append(*q, x.(envelope)) }
func (q *queue) Pop() any {
	old := *q
	e := old[len(old)-1]
	*q = old[:len(old)-1]
	return e
}

// Network is a simulated, partitionable message bus.
type Network struct {
	cfg      NetworkConfig
	rng      *rand.Rand
	seq      uint64
	inflight queue
	blocked  map[link]bool
	stats    NetworkStats
}

// NewNetwork builds a network whose randomness comes from rng.
func NewNetwork(cfg NetworkConfig, rng *rand.Rand) (*Network, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	return &Network{cfg: cfg, rng: rng, blocked: map[link]bool{}}, nil
}

// Send schedules m for delivery, or loses it.
func (n *Network) Send(now uint64, m raft.Message) {
	n.stats.Sent++
	if n.blocked[link{m.From, m.To}] {
		n.stats.Blocked++
		return
	}
	if n.rng.Float64() < n.cfg.DropRate {
		n.stats.Dropped++
		return
	}
	copies := 1
	if n.rng.Float64() < n.cfg.DuplicateRate {
		copies = 2
		n.stats.Duplicated++
	}
	for range copies {
		delay := n.cfg.MinDelay + n.rng.Intn(n.cfg.MaxDelay-n.cfg.MinDelay+1)
		n.seq++
		heap.Push(&n.inflight, envelope{at: now + uint64(delay), seq: n.seq, msg: m})
	}
}

// Due removes and returns every message whose delivery time has come.
// A message in flight when its link was cut is lost.
func (n *Network) Due(now uint64) []raft.Message {
	var out []raft.Message
	for n.inflight.Len() > 0 && n.inflight[0].at <= now {
		e := heap.Pop(&n.inflight).(envelope)
		if n.blocked[link{e.msg.From, e.msg.To}] {
			n.stats.Blocked++
			continue
		}
		n.stats.Delivered++
		out = append(out, e.msg)
	}
	return out
}

// Partition splits the nodes into groups that can talk only among
// themselves. Nodes not listed in any group are cut off from everyone.
func (n *Network) Partition(all []raft.NodeID, groups ...[]raft.NodeID) {
	group := map[raft.NodeID]int{}
	for g, members := range groups {
		for _, id := range members {
			group[id] = g + 1
		}
	}
	n.blocked = map[link]bool{}
	for _, a := range all {
		for _, b := range all {
			if a != b && (group[a] == 0 || group[a] != group[b]) {
				n.blocked[link{a, b}] = true
			}
		}
	}
}

// Cut blocks the one-way link from -> to, for asymmetric failures.
func (n *Network) Cut(from, to raft.NodeID) { n.blocked[link{from, to}] = true }

// Heal restores every link.
func (n *Network) Heal() { n.blocked = map[link]bool{} }

// Stats returns message counters.
func (n *Network) Stats() NetworkStats { return n.stats }
