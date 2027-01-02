package raft

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
)

// Config configures a Node. Zero values of the tunables pick the defaults.
type Config struct {
	// ID is this node's identity; it must appear in Peers.
	ID NodeID
	// Peers lists every voting member, this node included.
	Peers []NodeID
	// Storage supplies the state persisted before a restart.
	Storage Storage

	// ElectionTick is the base election timeout, in ticks. Each node draws
	// its actual timeout from [ElectionTick, 2*ElectionTick) so that split
	// votes resolve quickly (§5.2). Default 10.
	ElectionTick int
	// HeartbeatTick is how often a leader sends heartbeats. It must be well
	// below ElectionTick. Default 1.
	HeartbeatTick int
	// MaxEntriesPerMsg caps the entries in one AppendEntries. Default 64.
	MaxEntriesPerMsg int

	// PreVote enables the Pre-Vote phase, which stops a node that rejoins
	// after a partition from forcing the healthy majority into a new term.
	PreVote bool
	// CheckQuorum makes a leader step down when it has not heard from a
	// majority within an election timeout, and makes followers ignore vote
	// requests while they have a live leader (leader stickiness).
	CheckQuorum bool

	// Seed makes the randomized election timeout reproducible.
	Seed int64
	// Logger receives protocol events. Nil discards them.
	Logger *slog.Logger
}

const (
	defaultElectionTick  = 10
	defaultHeartbeatTick = 1
	defaultMaxEntries    = 64
)

// withDefaults returns a validated copy of c with defaults filled in.
func (c Config) withDefaults() (Config, error) {
	if c.ID == None {
		return c, errors.New("raft: config ID must be non-zero")
	}
	if c.Storage == nil {
		return c, errors.New("raft: config Storage is required")
	}
	if !slices.Contains(c.Peers, c.ID) {
		return c, fmt.Errorf("raft: peers %v do not include self %d", c.Peers, c.ID)
	}
	peers := slices.Clone(c.Peers)
	slices.Sort(peers)
	for i, p := range peers {
		if p == None {
			return c, errors.New("raft: peer ID 0 is reserved")
		}
		if i > 0 && peers[i-1] == p {
			return c, fmt.Errorf("raft: duplicate peer %d", p)
		}
	}
	c.Peers = peers

	if c.ElectionTick == 0 {
		c.ElectionTick = defaultElectionTick
	}
	if c.HeartbeatTick == 0 {
		c.HeartbeatTick = defaultHeartbeatTick
	}
	if c.MaxEntriesPerMsg == 0 {
		c.MaxEntriesPerMsg = defaultMaxEntries
	}
	if c.HeartbeatTick < 0 || c.MaxEntriesPerMsg < 0 {
		return c, errors.New("raft: tick and size settings must be positive")
	}
	if c.ElectionTick <= c.HeartbeatTick {
		return c, fmt.Errorf("raft: ElectionTick (%d) must exceed HeartbeatTick (%d)", c.ElectionTick, c.HeartbeatTick)
	}
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	return c, nil
}
