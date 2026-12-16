package lsm

import (
	"bytes"
	"errors"
	"math"
	"path/filepath"
	"slices"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/sstable"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// buildPolicy controls what buildTables keeps and how it splits its output.
type buildPolicy struct {
	// snapshots are the sequence numbers that readers may still ask for, in
	// ascending order. The last one is the newest visible write.
	snapshots []uint64
	// isBottom reports that no older data for a user key exists below the
	// output, so a tombstone has nothing left to hide. Nil keeps tombstones.
	isBottom func(user []byte) bool
	// tableSize is the size at which a new output table starts.
	tableSize uint64
}

// retention decides, while merging, which versions a reader could still see.
//
// The live snapshots cut the sequence numbers into stripes: (-inf, s0], (s0,
// s1], and so on. Every reader in a stripe sees the same version of a key, the
// newest one in it, so all others can be dropped.
type retention struct {
	policy  buildPolicy
	started bool
	user    []byte // user key of the previous entry
	stripe  int    // stripe of the previous version of user, or -1
}

// keep reports whether the entry is needed. Entries must arrive in key order.
func (r *retention) keep(key base.Key) (keep, newUser bool) {
	newUser = !r.started || !bytes.Equal(r.user, key.User)
	if newUser {
		r.started = true
		r.user = append(r.user[:0], key.User...)
		r.stripe = -1
	}
	stripe, _ := slices.BinarySearch(r.policy.snapshots, key.Seq())
	if stripe == r.stripe {
		return false, newUser
	}
	r.stripe = stripe
	if key.Kind() == base.KindDelete && stripe == 0 && r.policy.isBottom != nil && r.policy.isBottom(key.User) {
		return false, newUser
	}
	return true, newUser
}

// buildTables writes the entries of it that policy keeps into new, durable
// tables. It is the common engine of flushes, recovery and compactions.
func (db *DB) buildTables(it base.Iterator, policy buildPolicy) (tables []*table, err error) {
	var out *tableBuilder
	defer func() {
		if err == nil {
			return
		}
		if out != nil {
			out.abandon()
		}
		// The manifest has never seen these, so they can go right away.
		for _, t := range tables {
			t.obsolete.Store(true)
			t.refs.Store(1)
			t.unref()
		}
		tables = nil
	}()

	finish := func() error {
		t, err := out.finish()
		out = nil
		if err != nil {
			return err
		}
		tables = append(tables, t)
		return nil
	}

	retain := retention{policy: policy}
	split := false
	for it.First(); it.Valid(); it.Next() {
		key := it.Key()
		keep, newUser := retain.keep(key)
		// Split only between user keys, so that a lookup below L0 never has to
		// search two tables of a level.
		if newUser && split && out != nil {
			if err := finish(); err != nil {
				return tables, err
			}
			split = false
		}
		if !keep {
			continue
		}
		if out == nil {
			if out, err = db.newTableBuilder(); err != nil {
				return tables, err
			}
		}
		if err := out.w.Add(key, it.Value()); err != nil {
			return tables, err
		}
		split = out.w.EstimatedSize() >= policy.tableSize
	}
	if err := it.Err(); err != nil {
		return tables, err
	}
	if out != nil {
		if err := finish(); err != nil {
			return tables, err
		}
	}
	if len(tables) > 0 {
		return tables, db.fs.SyncDir(db.dir)
	}
	return tables, nil
}

// flushPolicy writes a memtable as a single table, whatever its size. Deeper
// levels may hold what the tombstones hide, so they are all kept.
func flushPolicy(snapshots []uint64) buildPolicy {
	return buildPolicy{snapshots: snapshots, tableSize: math.MaxUint64}
}

type tableBuilder struct {
	db   *DB
	num  uint64
	path string
	f    vfs.File
	w    *sstable.Writer
}

func (db *DB) newTableBuilder() (*tableBuilder, error) {
	num := db.allocFileNum()
	path := filepath.Join(db.dir, tableName(num))
	f, err := db.fs.Create(path)
	if err != nil {
		return nil, err
	}
	w := sstable.NewWriter(f, sstable.WriterOptions{
		BlockSize:       db.opts.BlockSize,
		BloomBitsPerKey: db.opts.BloomBitsPerKey,
	})
	return &tableBuilder{db: db, num: num, path: path, f: f, w: w}, nil
}

func (b *tableBuilder) finish() (*table, error) {
	summary, err := b.w.Finish()
	if err == nil {
		err = b.f.Sync()
	}
	if err := errors.Join(err, b.f.Close()); err != nil {
		_ = b.db.fs.Remove(b.path) // best effort; Open removes strays
		return nil, err
	}
	return b.db.openTable(tableMeta{
		Num:        b.num,
		Size:       summary.Size,
		Smallest:   summary.Smallest,
		Largest:    summary.Largest,
		Entries:    summary.Entries,
		Tombstones: summary.Tombstones,
	})
}

func (b *tableBuilder) abandon() {
	_ = b.f.Close()
	_ = b.db.fs.Remove(b.path)
}
