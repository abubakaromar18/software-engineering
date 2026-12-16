package lsm

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sync"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/cache"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/record"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// Recovery reports what Open found in the write-ahead logs.
type Recovery struct {
	// Operations is the number of logged writes replayed into tables.
	Operations uint64
	// TornBytes is the size of the incomplete tail dropped from the newest log,
	// left behind by a crash in the middle of a write.
	TornBytes int
}

// Open opens the database in dir, creating it if necessary, and recovers any
// writes that were logged but not yet flushed. Only one process at a time can
// have a database open.
func Open(dir string, options Options) (_ *DB, err error) {
	opts, err := options.withDefaults()
	if err != nil {
		return nil, err
	}
	if opts.MustExist {
		f, err := opts.fs.Open(filepath.Join(dir, currentName))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNoDatabase, dir)
		} else if err != nil {
			return nil, err
		}
		f.Close()
	}
	if err := opts.fs.MkdirAll(dir); err != nil {
		return nil, err
	}
	lock, err := opts.fs.Lock(filepath.Join(dir, lockName))
	if errors.Is(err, vfs.ErrLocked) {
		return nil, fmt.Errorf("%w: %s", ErrLocked, dir)
	} else if err != nil {
		return nil, err
	}

	db := &DB{
		dir:       dir,
		opts:      opts,
		fs:        opts.fs,
		log:       opts.Logger,
		lock:      lock,
		cache:     cache.New(opts.CacheSize),
		commits:   make(chan *commitRequest),
		closing:   make(chan struct{}),
		snapshots: map[*Snapshot]struct{}{},
	}
	db.changed = sync.NewCond(&db.mu)
	if err := db.recover(); err != nil {
		if db.current != nil {
			db.current.unref()
		}
		lock.Close()
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	db.loops.Add(3)
	go db.commitLoop()
	go db.flushLoop()
	go db.compactLoop()
	db.waitForL0()
	return db, nil
}

// waitForL0 lets compaction catch up if needed. Every Open with a non-empty log
// adds an L0 table, so without this a program that only ever opens, writes a
// little and closes again could accumulate any number of them.
func (db *DB) waitForL0() {
	db.mu.Lock()
	defer db.mu.Unlock()
	for len(db.current.levels[0]) >= db.opts.L0StopTrigger && db.failure == nil {
		db.changed.Wait()
	}
}

// recover loads the state from disk. The order of its writes matters, as a crash
// during recovery must itself be recoverable. The old logs stay until the new
// manifest, which lists the tables made from them, has become current in a
// single atomic step.
func (db *DB) recover() error {
	state, exists, err := loadManifest(db.fs, db.dir)
	if err != nil {
		return err
	}
	logs, maxNum, hasTables, err := db.scanFiles()
	if err != nil {
		return err
	}
	if !exists && hasTables {
		return base.Corruptf("there are tables but no CURRENT file")
	}
	db.nextFile.Store(max(state.nextFile, maxNum+1))

	if err := db.openVersion(state); err != nil {
		return err
	}
	logs = slices.DeleteFunc(logs, func(num uint64) bool { return num < state.logNum })
	tables, lastSeq, err := db.replayLogs(logs, state.flushedSeq)
	if err != nil {
		return err
	}
	var edit versionEdit
	for _, t := range tables {
		edit.added = append(edit.added, leveledTable{0, t})
	}
	recovered := db.current.apply(edit)
	db.current.unref()
	db.current = recovered

	// Once this manifest is current the old logs are dead, even though the new
	// log does not exist yet: a missing log is the same as an empty one.
	logNum, manifestNum := db.allocFileNum(), db.allocFileNum()
	db.manifest, err = createManifest(db.fs, db.dir, manifestNum, logNum, lastSeq, db.nextFile.Load(), db.current)
	if err != nil {
		return err
	}
	if db.wal, err = db.createLog(logNum); err != nil {
		return errors.Join(err, db.manifest.w.Close())
	}
	db.mem = newMemtable(logNum)
	db.flushed = lastSeq
	db.visibleSeq.Store(lastSeq)
	db.removeStrayFiles()
	return nil
}

func (db *DB) scanFiles() (logs []uint64, maxNum uint64, hasTables bool, err error) {
	names, err := db.fs.List(db.dir)
	if err != nil {
		return nil, 0, false, err
	}
	for _, name := range names {
		kind, num := parseName(name)
		maxNum = max(maxNum, num)
		hasTables = hasTables || kind == tableFile
		if kind == logFile {
			logs = append(logs, num)
		}
	}
	slices.Sort(logs)
	return logs, maxNum, hasTables, nil
}

// openVersion opens every table in the manifest and makes them db.current.
func (db *DB) openVersion(state manifestState) error {
	var edit versionEdit
	for level, metas := range state.levels {
		for _, meta := range metas {
			t, err := db.openTable(meta)
			if err != nil {
				for _, opened := range edit.added {
					opened.table.Close()
				}
				if errors.Is(err, fs.ErrNotExist) {
					err = base.Corruptf("table %06d is missing", meta.Num)
				}
				return err
			}
			edit.added = append(edit.added, leveledTable{level, t})
		}
	}
	db.current = (&version{}).apply(edit)
	return db.current.checkDisjoint()
}

// replayLogs turns the logged writes after flushedSeq into L0 tables.
func (db *DB) replayLogs(logs []uint64, flushedSeq uint64) (tables []*table, lastSeq uint64, err error) {
	lastSeq = flushedSeq
	mt := newMemtable(0)
	flush := func() error {
		if mt.size() == 0 {
			return nil
		}
		// Nobody can hold a snapshot yet, so only the newest versions matter.
		built, err := db.buildTables(mt.list.NewIterator(), flushPolicy([]uint64{lastSeq}))
		tables = append(tables, built...)
		mt = newMemtable(0)
		return err
	}
	defer func() {
		if err != nil {
			for _, t := range tables {
				t.Close()
			}
			tables = nil
		}
	}()

	for i, num := range logs {
		data, err := vfs.ReadFile(db.fs, filepath.Join(db.dir, logName(num)))
		if err != nil {
			return tables, 0, err
		}
		torn, err := record.Replay(data, num, func(rec []byte) error {
			firstSeq, count, err := mt.apply(rec)
			if err != nil {
				return err
			}
			if firstSeq != lastSeq+1 {
				return base.Corruptf("log %06d: expected write %d, found %d", num, lastSeq+1, firstSeq)
			}
			lastSeq += uint64(count)
			db.recovery.Operations += uint64(count)
			if mt.size() >= int64(db.opts.MemtableSize) {
				return flush()
			}
			return nil
		})
		if err != nil {
			return tables, 0, err
		}
		if torn > 0 && i < len(logs)-1 {
			// It was synced in full before its successor was created.
			return tables, 0, base.Corruptf("log %06d is damaged, but is not the newest log", num)
		}
		db.recovery.TornBytes = torn
	}
	err = flush()
	return tables, lastSeq, err
}

// removeStrayFiles deletes what a crash, or a failed removal, left behind. An
// error only means that the next Open will try again.
func (db *DB) removeStrayFiles() {
	live := map[uint64]bool{db.manifest.num: true, db.mem.logNum: true}
	for _, tables := range db.current.levels {
		for _, t := range tables {
			live[t.meta.Num] = true
		}
	}
	names, err := db.fs.List(db.dir)
	if err != nil {
		return
	}
	for _, name := range names {
		kind, num := parseName(name)
		if kind == tempFile || kind != otherFile && !live[num] {
			db.log.Info("removing stray file", "name", name)
			_ = db.fs.Remove(filepath.Join(db.dir, name))
		}
	}
}
