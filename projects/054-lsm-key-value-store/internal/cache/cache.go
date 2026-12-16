// Package cache is a sharded LRU cache for table blocks, bounded by bytes.
package cache

import (
	"container/list"
	"sync"
	"sync/atomic"
)

const shardCount = 16 // a power of two

// Key identifies a block. File numbers are never reused while a database is
// open, so entries of a deleted table are never hit and simply age out.
type Key struct{ File, Offset uint64 }

// Cache maps block locations to block contents. A nil *Cache caches nothing.
type Cache struct {
	shards       [shardCount]shard
	hits, misses atomic.Uint64
}

type shard struct {
	mu       sync.Mutex
	entries  map[Key]*list.Element
	lru      list.List // most recently used first
	size     int
	capacity int
}

type entry struct {
	key   Key
	block []byte
}

// New returns a cache holding up to capacity bytes, or nil if it is not positive.
func New(capacity int) *Cache {
	if capacity <= 0 {
		return nil
	}
	c := &Cache{}
	for i := range c.shards {
		c.shards[i].entries = map[Key]*list.Element{}
		c.shards[i].capacity = capacity / shardCount
	}
	return c
}

func (c *Cache) shard(k Key) *shard {
	h := (k.File*0x9e3779b97f4a7c15 ^ k.Offset) * 0xff51afd7ed558ccd
	return &c.shards[h>>60%shardCount]
}

// Get returns a cached block. The caller must not modify it.
func (c *Cache) Get(k Key) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	s := c.shard(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[k]
	if !ok {
		c.misses.Add(1)
		return nil, false
	}
	c.hits.Add(1)
	s.lru.MoveToFront(e)
	return e.Value.(*entry).block, true
}

// Put adds a block, evicting the least recently used ones to make room. Blocks
// larger than a shard are not cached.
func (c *Cache) Put(k Key, block []byte) {
	if c == nil {
		return
	}
	s := c.shard(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[k]; ok || len(block) > s.capacity {
		return // present already: two readers missed at the same time
	}
	s.entries[k] = s.lru.PushFront(&entry{k, block})
	s.size += len(block)
	for s.size > s.capacity {
		oldest := s.lru.Remove(s.lru.Back()).(*entry)
		delete(s.entries, oldest.key)
		s.size -= len(oldest.block)
	}
}

// Counts returns how many lookups hit and missed.
func (c *Cache) Counts() (hits, misses uint64) {
	if c == nil {
		return 0, 0
	}
	return c.hits.Load(), c.misses.Load()
}
