package lsm

import (
	"path/filepath"
	"slices"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/record"
)

// maxGroupSize limits how many bytes of concurrent writes share one log record.
const maxGroupSize = 1 << 20

// commitRequest asks commitLoop to commit a batch, or, if batch is nil, to
// rotate the memtable so that it gets flushed.
type commitRequest struct {
	batch *Batch
	done  chan error
}

// Put sets the value of key.
func (db *DB) Put(key, value []byte) error {
	var b Batch
	b.Put(key, value)
	return db.Write(&b)
}

// Delete removes key. Deleting a missing key is not an error.
func (db *DB) Delete(key []byte) error {
	var b Batch
	b.Delete(key)
	return db.Write(&b)
}

// Write applies a batch atomically. When it returns nil the batch is visible to
// new reads and, unless Options.NoSync is set, durable. If the disk fails, it
// is unknown whether the batch will be there after reopening.
func (db *DB) Write(b *Batch) error {
	if err := b.validate(); err != nil {
		return err
	}
	if b.Len() == 0 {
		return nil
	}
	return db.submit(b)
}

func (db *DB) submit(b *Batch) error {
	req := &commitRequest{batch: b, done: make(chan error, 1)}
	select {
	case db.commits <- req:
		return <-req.done
	case <-db.closing:
		return ErrClosed
	}
}

// commitLoop is the only writer of the log and the memtable.
func (db *DB) commitLoop() {
	defer db.loops.Done()
	for {
		select {
		case <-db.closing:
			return
		case req := <-db.commits:
			group := db.gatherGroup(req)
			var err error
			if group[0].batch == nil {
				err = db.rotateMemtable()
			} else {
				err = db.commitGroup(group)
			}
			for _, r := range group {
				r.done <- err
			}
		}
	}
}

// gatherGroup implements group commit. Writers that arrived during the previous
// fsync are waiting on the channel by now; all of them can share the next one.
func (db *DB) gatherGroup(first *commitRequest) []*commitRequest {
	group := []*commitRequest{first}
	if first.batch == nil {
		return group
	}
	for size := len(first.batch.ops); size < maxGroupSize; {
		select {
		case req := <-db.commits:
			if req.batch == nil {
				// A flush request: every write that precedes it has been
				// committed or is in this group, so it can be served first.
				req.done <- db.rotateMemtable()
				continue
			}
			group = append(group, req)
			size += len(req.batch.ops)
		default:
			return group
		}
	}
	return group
}

func (db *DB) commitGroup(group []*commitRequest) error {
	if db.mem.size() >= int64(db.opts.MemtableSize) {
		if err := db.rotateMemtable(); err != nil {
			return err
		}
	} else if err := db.writable(); err != nil {
		return err
	}

	batches := make([]*Batch, len(group))
	for i, r := range group {
		batches[i] = r.batch
	}
	firstSeq := db.visibleSeq.Load() + 1
	rec, count := encodeLogRecord(firstSeq, batches)
	if err := db.wal.Append(rec); err != nil {
		return db.fail("append to log", err)
	}
	if !db.opts.NoSync {
		if err := db.wal.Sync(); err != nil {
			return db.fail("sync log", err)
		}
	}
	if _, _, err := db.mem.apply(rec); err != nil {
		return db.fail("apply log record", err)
	}
	// Publishing the last sequence number reveals the whole group at once.
	db.visibleSeq.Store(firstSeq + uint64(count) - 1)

	db.metrics.groups.Add(1)
	db.metrics.batches.Add(uint64(len(group)))
	db.metrics.bytesWritten.Add(uint64(len(rec) - logRecordHeader))
	return nil
}

// writable returns the reason writes are refused, if any.
func (db *DB) writable() error {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.writableLocked()
}

func (db *DB) writableLocked() error {
	if db.failure != nil {
		return db.failure
	}
	if db.closed {
		return ErrClosed
	}
	return nil
}

// rotateMemtable queues the memtable for flushing and starts a new one with a
// new log. It runs on commitLoop. If flushing or compaction is too far behind it
// waits, which is how the store pushes back on writers.
func (db *DB) rotateMemtable() error {
	db.mu.Lock()
	stalled := false
	for db.writableLocked() == nil &&
		(len(db.imm) >= db.opts.MaxImmutable || len(db.current.levels[0]) >= db.opts.L0StopTrigger) {
		if !stalled {
			stalled = true
			db.metrics.stalls.Add(1)
		}
		db.changed.Wait()
	}
	err := db.writableLocked()
	db.mu.Unlock()
	if err != nil || db.mem.size() == 0 {
		return err
	}

	// Recovery only tolerates a torn tail in the newest log, so this one must
	// be complete on disk before a newer one exists.
	if err := db.wal.Sync(); err != nil {
		return db.fail("sync log", err)
	}
	num := db.allocFileNum()
	wal, err := db.createLog(num)
	if err != nil {
		return db.fail("create log", err)
	}
	if err := db.wal.Close(); err != nil {
		db.log.Warn("close log", "err", err) // it is synced, so nothing is lost
	}
	db.wal = wal

	db.mu.Lock()
	defer db.mu.Unlock()
	db.imm = append(slices.Clone(db.imm), db.mem)
	db.mem = newMemtable(num)
	db.changed.Broadcast()
	return nil
}

func (db *DB) createLog(num uint64) (*record.Writer, error) {
	f, err := db.fs.Create(filepath.Join(db.dir, logName(num)))
	if err != nil {
		return nil, err
	}
	if err := db.fs.SyncDir(db.dir); err != nil {
		f.Close()
		return nil, err
	}
	return record.NewWriter(f, num), nil
}

// Flush writes everything committed so far to tables.
func (db *DB) Flush() error {
	target := db.visibleSeq.Load()
	if err := db.submit(nil); err != nil {
		return err
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	for db.flushed < target {
		if err := db.writableLocked(); err != nil {
			return err
		}
		db.changed.Wait()
	}
	return nil
}
