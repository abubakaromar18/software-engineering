package cache

import (
	"sync"
	"testing"
)

func TestEvictsLeastRecentlyUsed(t *testing.T) {
	c := New(shardCount * 100)
	// Find keys that share a shard, so that the order is predictable.
	var keys []Key
	for off := uint64(0); len(keys) < 4; off++ {
		if k := (Key{1, off}); c.shard(k) == c.shard(Key{1, 0}) {
			keys = append(keys, k)
		}
	}
	for _, k := range keys[:3] {
		c.Put(k, make([]byte, 33))
	}
	c.Get(keys[0])
	c.Put(keys[3], make([]byte, 33))
	for i, want := range []bool{true, false, true, true} {
		if _, ok := c.Get(keys[i]); ok != want {
			t.Errorf("key %d cached = %v, want %v", i, ok, want)
		}
	}
	if hits, misses := c.Counts(); hits != 4 || misses != 1 {
		t.Errorf("%d hits, %d misses", hits, misses)
	}
}

func TestOversizedAndDisabled(t *testing.T) {
	c := New(shardCount * 10)
	c.Put(Key{1, 1}, make([]byte, 11))
	if _, ok := c.Get(Key{1, 1}); ok {
		t.Error("cached a block larger than its shard")
	}
	off := New(-1)
	off.Put(Key{1, 1}, []byte("x"))
	if _, ok := off.Get(Key{1, 1}); ok {
		t.Error("a disabled cache returned a block")
	}
}

func TestStaysWithinCapacityUnderConcurrency(t *testing.T) {
	const capacity = 64 << 10
	c := New(capacity)
	var wg sync.WaitGroup
	for w := range uint64(4) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range uint64(5000) {
				k := Key{i % 50, (i * (w + 1)) % 97}
				if block, ok := c.Get(k); ok && len(block) != int(k.Offset) {
					t.Errorf("wrong block for %v", k)
				}
				c.Put(k, make([]byte, k.Offset))
			}
		}()
	}
	wg.Wait()
	total := 0
	for i := range c.shards {
		total += c.shards[i].size
	}
	if total > capacity {
		t.Errorf("holds %d bytes of %d", total, capacity)
	}
}
