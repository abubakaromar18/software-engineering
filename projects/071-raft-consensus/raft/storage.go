package raft

import (
	"fmt"
	"slices"
	"sync"
)

// Storage is the durable home of a node's HardState and log. The node reads
// it once, in NewNode; the application writes to it from each Ready.
type Storage interface {
	// InitialState returns what was persisted before the last shutdown.
	InitialState() (HardState, []Entry, error)
	// Save durably stores hs (if non-nil) and entries. The stored log is
	// truncated at entries[0].Index before the new entries are written.
	Save(hs *HardState, entries []Entry) error
}

// MemoryStorage is a Storage kept in memory. In the simulator it outlives the
// Node that uses it, which is exactly what a disk does across a crash.
// It is safe for concurrent use.
type MemoryStorage struct {
	mu      sync.Mutex
	hs      HardState
	entries []Entry // entries[i] has Index i+1
}

// NewMemoryStorage returns an empty storage, as for a brand-new node.
func NewMemoryStorage() *MemoryStorage { return &MemoryStorage{} }

// InitialState implements Storage.
func (s *MemoryStorage) InitialState() (HardState, []Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hs, slices.Clone(s.entries), nil
}

// Save implements Storage.
func (s *MemoryStorage) Save(hs *HardState, entries []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(entries) > 0 {
		first := entries[0].Index
		if first == 0 || first > uint64(len(s.entries))+1 {
			return fmt.Errorf("raft: saving from index %d would leave a gap after %d", first, len(s.entries))
		}
		s.entries = append(s.entries[:first-1], entries...)
	}
	if hs != nil {
		s.hs = *hs
	}
	return nil
}

// HardState returns the persisted HardState.
func (s *MemoryStorage) HardState() HardState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hs
}

// Entries returns a copy of the persisted log.
func (s *MemoryStorage) Entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.entries)
}
