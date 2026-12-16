package lsm

import (
	"errors"
	"sync/atomic"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/bloom"
)

// metrics are the internal counters behind Stats.
type metrics struct {
	batches, groups, bytesWritten      atomic.Uint64
	flushes, bytesFlushed              atomic.Uint64
	compactions, moves, bytesCompacted atomic.Uint64
	stalls                             atomic.Uint64
	tableProbes, bloomSkips            atomic.Uint64
}

// LevelStats describes one level.
type LevelStats struct {
	Tables     int
	Bytes      int64
	Entries    uint64
	Tombstones uint64
}

// Stats is a point-in-time summary. The counters start at zero on Open.
type Stats struct {
	Levels        [numLevels]LevelStats
	MemtableBytes int64
	Recovery      Recovery

	Batches      uint64 // committed batches
	Groups       uint64 // log records they were committed in, one fsync each
	BytesWritten uint64 // encoded size of the committed operations

	Flushes        uint64
	BytesFlushed   uint64
	Compactions    uint64
	TableMoves     uint64 // compactions that only relinked a table
	BytesCompacted uint64
	WriteStalls    uint64 // times writers had to wait for background work

	TableProbes uint64 // tables searched by Get
	BloomSkips  uint64 // tables a Bloom filter let Get skip
	CacheHits   uint64
	CacheMisses uint64
}

// WriteAmplification is how many bytes went to disk per byte of data written.
func (s Stats) WriteAmplification() float64 {
	if s.BytesWritten == 0 {
		return 0
	}
	// The log accounts for the first BytesWritten.
	return float64(s.BytesWritten+s.BytesFlushed+s.BytesCompacted) / float64(s.BytesWritten)
}

// Stats returns current statistics. It works on a closed database too, where
// the levels are empty.
func (db *DB) Stats() Stats {
	m := &db.metrics
	s := Stats{
		Recovery:       db.recovery,
		Batches:        m.batches.Load(),
		Groups:         m.groups.Load(),
		BytesWritten:   m.bytesWritten.Load(),
		Flushes:        m.flushes.Load(),
		BytesFlushed:   m.bytesFlushed.Load(),
		Compactions:    m.compactions.Load(),
		TableMoves:     m.moves.Load(),
		BytesCompacted: m.bytesCompacted.Load(),
		WriteStalls:    m.stalls.Load(),
		TableProbes:    m.tableProbes.Load(),
		BloomSkips:     m.bloomSkips.Load(),
	}
	s.CacheHits, s.CacheMisses = db.cache.Counts()

	state, err := db.acquire()
	if err != nil {
		return s
	}
	defer state.version.unref()
	s.MemtableBytes = state.mem.size()
	for _, mt := range state.imm {
		s.MemtableBytes += mt.size()
	}
	for level, tables := range state.version.levels {
		l := &s.Levels[level]
		l.Tables, l.Bytes = len(tables), totalSize(tables)
		for _, t := range tables {
			l.Entries += t.meta.Entries
			l.Tombstones += t.meta.Tombstones
		}
	}
	return s
}

// Verify reads every table in full and checks checksums, key order, key ranges,
// entry counts and Bloom filters. It returns all the problems it finds.
func (db *DB) Verify() error {
	state, err := db.acquire()
	if err != nil {
		return err
	}
	defer state.version.unref()
	errs := []error{state.version.checkDisjoint()}
	for _, tables := range state.version.levels {
		for _, t := range tables {
			errs = append(errs, verifyTable(t))
		}
	}
	return errors.Join(errs...)
}

func verifyTable(t *table) error {
	corruptf := func(problem string) error { return base.Corruptf("table %06d: %s", t.meta.Num, problem) }
	var last base.Key
	var entries, tombstones uint64
	it := t.NewIterator(false)
	for it.First(); it.Valid(); it.Next() {
		key := it.Key()
		if entries > 0 && base.Compare(last, key) >= 0 {
			return corruptf("keys out of order")
		}
		if !t.overlaps(key.User, key.User) {
			return corruptf("key outside the range in the manifest")
		}
		if !t.MayContain(bloom.Hash(key.User)) {
			return corruptf("key missing from the Bloom filter")
		}
		entries++
		if key.Kind() == base.KindDelete {
			tombstones++
		}
		last = base.Key{User: append(last.User[:0], key.User...), Trailer: key.Trailer}
	}
	if err := it.Err(); err != nil {
		return err
	}
	if entries != t.meta.Entries || tombstones != t.meta.Tombstones {
		return corruptf("entry count differs from the manifest")
	}
	return nil
}
