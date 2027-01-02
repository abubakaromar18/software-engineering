// Package kv is a tiny key-value state machine driven by a Raft log. It is
// the "application" in the simulator: every node applies the same committed
// commands in the same order, so every replica ends up with the same map.
package kv

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
)

// Op is a state-machine operation.
type Op string

const (
	OpPut    Op = "put"
	OpDelete Op = "delete"
)

// Command is one client request, serialized into a log entry.
type Command struct {
	Op    Op     `json:"op"`
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
}

// Put and Delete are convenience constructors.
func Put(key, value string) Command { return Command{Op: OpPut, Key: key, Value: value} }
func Delete(key string) Command     { return Command{Op: OpDelete, Key: key} }

// Encode serializes the command for a log entry.
func (c Command) Encode() ([]byte, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// Decode parses a command from a log entry.
func Decode(data []byte) (Command, error) {
	var c Command
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("kv: decoding command: %w", err)
	}
	return c, c.validate()
}

func (c Command) validate() error {
	if c.Key == "" {
		return errors.New("kv: empty key")
	}
	switch c.Op {
	case OpPut, OpDelete:
		return nil
	default:
		return fmt.Errorf("kv: unknown op %q", c.Op)
	}
}

// Store is the replicated map.
type Store struct {
	data    map[string]string
	applied uint64
}

// New returns an empty store.
func New() *Store { return &Store{data: map[string]string{}} }

// Apply executes the entry at index. Entries must arrive in index order;
// empty entries are the leader's no-ops and only advance the index.
func (s *Store) Apply(index uint64, data []byte) error {
	if index != s.applied+1 {
		return fmt.Errorf("kv: applying index %d after %d", index, s.applied)
	}
	s.applied = index
	if len(data) == 0 {
		return nil
	}
	c, err := Decode(data)
	if err != nil {
		return err
	}
	switch c.Op {
	case OpPut:
		s.data[c.Key] = c.Value
	case OpDelete:
		delete(s.data, c.Key)
	}
	return nil
}

// Get reads a key.
func (s *Store) Get(key string) (string, bool) {
	v, ok := s.data[key]
	return v, ok
}

// Applied is the index of the last applied entry.
func (s *Store) Applied() uint64 { return s.applied }

// Snapshot returns a copy of the map.
func (s *Store) Snapshot() map[string]string { return maps.Clone(s.data) }
