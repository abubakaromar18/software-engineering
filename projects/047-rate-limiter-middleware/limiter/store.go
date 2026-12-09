package limiter

import (
	"hash/fnv"
	"sync"
	"time"
)

// shardCount spreads keys over independent locks so that unrelated clients
// do not contend on one mutex. A power of two lets us mask instead of mod.
const shardCount = 32

// store is a sharded map from key to per-key algorithm state S, with
// opportunistic eviction of idle keys.
//
// Each algorithm supplies only a pure "update state, return decision"
// function; locking, lookup and eviction live here once.
type store[S any] struct {
	shards [shardCount]shard[S]
	ttl    time.Duration
}

type shard[S any] struct {
	mu        sync.Mutex
	entries   map[string]*entry[S]
	lastSweep time.Time
}

type entry[S any] struct {
	state    S
	lastSeen time.Time
}

func newStore[S any](ttl time.Duration) *store[S] {
	s := &store[S]{ttl: ttl}
	for i := range s.shards {
		s.shards[i].entries = make(map[string]*entry[S])
	}
	return s
}

func (s *store[S]) shardFor(key string) *shard[S] {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key)) // hash.Hash.Write never returns an error
	return &s.shards[h.Sum32()&(shardCount-1)]
}

// update runs fn on key's state under the shard lock. init creates the state
// the first time a key is seen (or after it was evicted).
func (s *store[S]) update(key string, now time.Time, init func() S, fn func(*S) Decision) Decision {
	sh := s.shardFor(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()

	sh.sweep(now, s.ttl)

	e, ok := sh.entries[key]
	if !ok {
		e = &entry[S]{state: init()}
		sh.entries[key] = e
	}
	e.lastSeen = now
	return fn(&e.state)
}

// sweep evicts idle entries at most once per ttl, so its O(n) cost is
// amortised over many requests rather than paid on each one.
// Callers must hold sh.mu.
func (sh *shard[S]) sweep(now time.Time, ttl time.Duration) {
	if ttl <= 0 || now.Sub(sh.lastSweep) < ttl {
		return
	}
	sh.lastSweep = now
	for k, e := range sh.entries {
		if now.Sub(e.lastSeen) >= ttl {
			delete(sh.entries, k)
		}
	}
}

// len reports how many keys are tracked (used by tests and metrics).
func (s *store[S]) len() int {
	n := 0
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.Lock()
		n += len(sh.entries)
		sh.mu.Unlock()
	}
	return n
}
