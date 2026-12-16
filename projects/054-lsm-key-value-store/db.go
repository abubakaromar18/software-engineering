// Package lsm is an embedded, ordered key-value store built on a log-structured
// merge-tree.
//
// Writes go to a write-ahead log and an in-memory table. Full memtables are
// flushed to immutable sorted tables, which background compaction merges down
// through levels of growing size. Reads take a consistent snapshot and never
// block writes. A DB is safe for concurrent use by multiple goroutines.
package lsm

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/cache"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/record"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// Errors that callers can test for with errors.Is.
var (
	ErrNotFound = errors.New("lsm: key not found")
	ErrClosed   = errors.New("lsm: database is closed")
	ErrTooLarge = errors.New("lsm: write is too large")
	// ErrLocked means that the database is already open elsewhere.
	ErrLocked = errors.New("lsm: database is locked")
	// ErrNoDatabase is returned by Open with Options.MustExist.
	ErrNoDatabase = errors.New("lsm: no database here")
	// ErrCorrupt means that stored data failed a checksum or consistency check.
	ErrCorrupt = base.ErrCorrupt
	// ErrReadOnly means that an earlier failure to write to disk has stopped
	// all further writes. Reopening the database recovers from it.
	ErrReadOnly = errors.New("lsm: database is read-only after a write failure")
)

// DB is an open database.
//
// Three goroutines do all the writing: commitLoop appends to the log and the
// memtable, flushLoop turns memtables into L0 tables, and compactLoop merges
// tables. They meet only in the fields guarded by mu, which nobody holds while
// doing I/O.
type DB struct {
	dir   string
	opts  Options
	fs    vfs.FS
	log   *slog.Logger
	lock  io.Closer
	cache *cache.Cache

	commits chan *commitRequest
	closing chan struct{} // closed by Close
	loops   sync.WaitGroup

	// wal belongs to commitLoop. Its file number is mem.logNum.
	wal *record.Writer

	nextFile   atomic.Uint64
	visibleSeq atomic.Uint64 // newest write that readers may see

	mu sync.RWMutex
	// changed is signalled whenever one of the fields below changes.
	changed   *sync.Cond
	mem       *memtable
	imm       []*memtable // full memtables, oldest first; copied on write
	current   *version
	snapshots map[*Snapshot]struct{}
	flushed   uint64 // all writes up to this sequence number are in tables
	failure   error  // sticky; set by the first failed disk write
	closed    bool

	// compactMu is held while compacting, so there is only one at a time.
	// Lock order: compactMu, manifestMu, mu.
	compactMu  sync.Mutex
	compactPos [numLevels][]byte // where the last compaction of a level ended

	manifestMu sync.Mutex
	manifest   *manifest

	metrics  metrics
	recovery Recovery
}

func (db *DB) allocFileNum() uint64 { return db.nextFile.Add(1) - 1 }

// Close waits for running background work, syncs the log and releases the
// directory. Unflushed writes stay in the log for the next Open. Iterators that
// are still open keep working. If the database had stopped accepting writes
// because of a failure, Close returns that failure.
func (db *DB) Close() error {
	db.mu.Lock()
	if db.closed {
		db.mu.Unlock()
		return ErrClosed
	}
	db.closed = true
	close(db.closing)
	db.changed.Broadcast()
	db.mu.Unlock()

	db.loops.Wait()
	db.compactMu.Lock() // a manual Compact may still be running
	defer db.compactMu.Unlock()

	err := db.failure
	if err == nil {
		err = db.wal.Sync()
	}
	err = errors.Join(err, db.wal.Close(), db.manifest.w.Close())
	db.current.unref()
	return errors.Join(err, db.lock.Close())
}

// fail makes the database read-only. A failed write or fsync leaves the file in
// an unknown state (the kernel may even have dropped the dirty pages), so
// retrying could acknowledge data that is not on disk. The only safe way on is
// to stop, and recover from what the disk really holds.
func (db *DB) fail(doing string, err error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.failure == nil {
		db.failure = fmt.Errorf("%w: %s: %w", ErrReadOnly, doing, err)
		db.log.Error("write failure; database is now read-only", "while", doing, "err", err)
		db.changed.Broadcast()
	}
	return db.failure
}

// readState is a consistent view of the database: everything up to seq.
type readState struct {
	mem     *memtable
	imm     []*memtable
	version *version
	seq     uint64
}

// acquire pins the current state. The sequence number must be read under the
// same lock as the version: a later compaction may drop versions that only an
// older sequence number can see. The caller must unref the version.
func (db *DB) acquire() (readState, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.closed {
		return readState{}, ErrClosed
	}
	db.current.ref()
	return readState{db.mem, db.imm, db.current, db.visibleSeq.Load()}, nil
}

// Get returns the value of key, or ErrNotFound. The caller owns the result.
func (db *DB) Get(key []byte) ([]byte, error) {
	s, err := db.acquire()
	if err != nil {
		return nil, err
	}
	defer s.version.unref()
	return db.get(s, key)
}

func (db *DB) get(s readState, user []byte) ([]byte, error) {
	key := base.SeekKey(user, s.seq)
	value, kind, found := s.mem.get(key)
	for i := len(s.imm) - 1; i >= 0 && !found; i-- {
		value, kind, found = s.imm[i].get(key)
	}
	if !found {
		var err error
		if value, kind, found, err = s.version.get(key, &db.metrics); err != nil {
			return nil, err
		}
	}
	if !found || kind == base.KindDelete {
		return nil, ErrNotFound
	}
	return append([]byte{}, value...), nil
}

// Snapshot is a frozen view of the database. It costs nothing to create, but
// while it exists compaction must keep the old versions it can see.
type Snapshot struct {
	db  *DB
	seq uint64
}

// Snapshot returns a view of everything written so far. Release it when done.
func (db *DB) Snapshot() (*Snapshot, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil, ErrClosed
	}
	s := &Snapshot{db, db.visibleSeq.Load()}
	db.snapshots[s] = struct{}{}
	return s, nil
}

func (s *Snapshot) acquire() (readState, error) {
	s.db.mu.RLock()
	_, live := s.db.snapshots[s]
	s.db.mu.RUnlock()
	if !live {
		return readState{}, errors.New("lsm: snapshot has been released")
	}
	state, err := s.db.acquire()
	state.seq = s.seq
	return state, err
}

// Get returns the value key had when the snapshot was taken, or ErrNotFound.
func (s *Snapshot) Get(key []byte) ([]byte, error) {
	state, err := s.acquire()
	if err != nil {
		return nil, err
	}
	defer state.version.unref()
	return s.db.get(state, key)
}

// Release ends the snapshot. It must not be in use by another goroutine.
// Iterators already created from it stay valid.
func (s *Snapshot) Release() {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	delete(s.db.snapshots, s)
}

// visibleSnapshots returns every sequence number that a read starting now or
// later may use, oldest first. db.mu must be held.
func (db *DB) visibleSnapshots() []uint64 {
	seqs := []uint64{db.visibleSeq.Load()}
	for s := range maps.Keys(db.snapshots) {
		seqs = append(seqs, s.seq)
	}
	slices.Sort(seqs)
	return slices.Compact(seqs)
}
