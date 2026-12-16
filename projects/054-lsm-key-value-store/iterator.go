package lsm

import (
	"bytes"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

// IterOptions restrict an iterator to a half-open key range [Lower, Upper). Nil
// means unbounded. The slices must not be modified while the iterator is open.
type IterOptions struct {
	Lower, Upper []byte
}

// PrefixRange returns the options that select exactly the keys starting with
// prefix.
func PrefixRange(prefix []byte) IterOptions {
	opts := IterOptions{Lower: prefix}
	// The upper bound is the prefix with its last byte incremented, after
	// dropping any trailing 0xff bytes, which have no successor.
	for i := len(prefix) - 1; i >= 0; i-- {
		if prefix[i] < 0xff {
			opts.Upper = append(append([]byte{}, prefix[:i]...), prefix[i]+1)
			break
		}
	}
	return opts
}

// Iterator walks live keys in ascending order over a fixed view of the
// database. Writes made after its creation are not visible. It must be closed,
// because it keeps replaced tables on disk. It is not safe for concurrent use.
//
//	it, err := db.NewIterator(lsm.IterOptions{})
//	...
//	defer it.Close()
//	for it.First(); it.Valid(); it.Next() {
//		use(it.Key(), it.Value())
//	}
//	err = it.Err()
type Iterator struct {
	merged  *mergingIter
	opts    IterOptions
	seq     uint64
	version *version // nil once closed
	key     []byte
	value   []byte
	valid   bool
}

// NewIterator returns an iterator over the current state. Position it with
// First or SeekGE before use.
func (db *DB) NewIterator(opts IterOptions) (*Iterator, error) {
	s, err := db.acquire()
	if err != nil {
		return nil, err
	}
	return newIterator(s, opts), nil
}

// NewIterator returns an iterator over the snapshot's state.
func (s *Snapshot) NewIterator(opts IterOptions) (*Iterator, error) {
	state, err := s.acquire()
	if err != nil {
		return nil, err
	}
	return newIterator(state, opts), nil
}

func newIterator(s readState, opts IterOptions) *Iterator {
	sources := []base.Iterator{s.mem.list.NewIterator()}
	for _, mt := range s.imm {
		sources = append(sources, mt.list.NewIterator())
	}
	sources = append(sources, levelIterators(&s.version.levels, true)...)
	return &Iterator{merged: newMergingIter(sources), opts: opts, seq: s.seq, version: s.version}
}

// First moves to the first key in range.
func (it *Iterator) First() { it.SeekGE(it.opts.Lower) }

// SeekGE moves to the first key in range that is at or after key.
func (it *Iterator) SeekGE(key []byte) {
	it.valid = false
	if it.version == nil {
		return
	}
	if bytes.Compare(key, it.opts.Lower) < 0 {
		key = it.opts.Lower
	}
	it.merged.SeekGE(base.SeekKey(key, it.seq))
	it.settle(false)
}

// Next moves to the following key. It does nothing if the iterator is not Valid.
func (it *Iterator) Next() {
	if !it.valid {
		return
	}
	it.merged.Next()
	it.settle(true)
}

// settle advances to the next entry a reader should see. Versions newer than
// the view are invisible. Of the others, the first one of each user key decides:
// it is the value, or a tombstone, and either way the older ones are skipped.
// decided says that it.key has been dealt with already.
func (it *Iterator) settle(decided bool) {
	it.valid = false
	for ; it.merged.Valid(); it.merged.Next() {
		key := it.merged.Key()
		if it.opts.Upper != nil && bytes.Compare(key.User, it.opts.Upper) >= 0 {
			return
		}
		if key.Seq() > it.seq || decided && bytes.Equal(key.User, it.key) {
			continue
		}
		it.key, decided = append(it.key[:0], key.User...), true
		if key.Kind() == base.KindSet {
			it.value, it.valid = it.merged.Value(), true
			return
		}
	}
}

// Valid reports whether the iterator is at an entry. When it turns false, check
// Err to tell the end of the range from a failure.
func (it *Iterator) Valid() bool { return it.valid }

// Key returns the current key. It is only valid until the iterator moves and
// must not be modified.
func (it *Iterator) Key() []byte { return it.key }

// Value returns the current value. It must not be modified.
func (it *Iterator) Value() []byte { return it.value }

// Err returns the error that ended the iteration, if any.
func (it *Iterator) Err() error { return it.merged.Err() }

// Close releases the iterator's view. Closing twice is harmless.
func (it *Iterator) Close() {
	it.valid = false
	if it.version != nil {
		it.version.unref()
		it.version = nil
	}
}
