package lsm

import (
	"path/filepath"
	"slices"
)

// flushLoop writes immutable memtables to L0, oldest first.
func (db *DB) flushLoop() {
	defer db.loops.Done()
	for {
		db.mu.Lock()
		for len(db.imm) == 0 && db.writableLocked() == nil {
			db.changed.Wait()
		}
		if db.writableLocked() != nil {
			db.mu.Unlock()
			return
		}
		mt := db.imm[0]
		nextLog := db.mem.logNum
		if len(db.imm) > 1 {
			nextLog = db.imm[1].logNum
		}
		snapshots := db.visibleSnapshots()
		db.mu.Unlock()

		if err := db.flush(mt, nextLog, snapshots); err != nil {
			_ = db.fail("flush", err)
			return
		}
	}
}

func (db *DB) flush(mt *memtable, nextLog uint64, snapshots []uint64) error {
	tables, err := db.buildTables(mt.list.NewIterator(), flushPolicy(snapshots))
	if err != nil {
		return err
	}
	var edit versionEdit
	for _, t := range tables {
		edit.added = append(edit.added, leveledTable{0, t})
	}

	db.manifestMu.Lock()
	db.manifest.logNum, db.manifest.flushedSeq = nextLog, mt.maxSeq
	err = db.install(edit, func() {
		// Readers see the memtable disappear and its table appear together.
		// Cloned, as reslicing would keep the memtable's memory reachable.
		db.imm = slices.Clone(db.imm[1:])
		db.flushed = mt.maxSeq
	})
	db.manifestMu.Unlock()
	if err != nil {
		return err
	}

	db.metrics.flushes.Add(1)
	db.metrics.bytesFlushed.Add(uint64(totalSize(tables)))
	db.log.Debug("flushed memtable", "seq", mt.maxSeq, "bytes", totalSize(tables))
	// The manifest no longer needs the log. If it cannot be removed now, the
	// next Open will do it.
	_ = db.fs.Remove(filepath.Join(db.dir, logName(mt.logNum)))
	return nil
}

// install records an edit in the manifest and then switches readers over to the
// new version. also runs under db.mu together with the switch. manifestMu must
// be held.
func (db *DB) install(edit versionEdit, also func()) error {
	// Only holders of manifestMu replace db.current, so it is stable here.
	if db.manifest.w.Size() > maxManifestSize {
		if err := db.rewriteManifest(); err != nil {
			return err
		}
	}
	if err := db.manifest.append(edit, db.nextFile.Load()); err != nil {
		return err
	}
	next := db.current.apply(edit)
	for _, r := range edit.removed {
		// A table that only moved to another level is still listed.
		if !next.lists(r.table) {
			r.table.obsolete.Store(true)
		}
	}

	db.mu.Lock()
	old := db.current
	db.current = next
	if also != nil {
		also()
	}
	db.changed.Broadcast()
	db.mu.Unlock()
	old.unref()
	return nil
}

// rewriteManifest replaces a manifest that has grown long with one that holds
// just the current state. The caller has already updated the manifest's log
// position for the edit it is about to append, so that must be put off until
// the edit itself is in.
func (db *DB) rewriteManifest() error {
	old := db.manifest
	db.mu.RLock()
	logNum, flushed := db.mem.logNum, db.flushed
	if len(db.imm) > 0 {
		logNum = db.imm[0].logNum
	}
	db.mu.RUnlock()

	m, err := createManifest(db.fs, db.dir, db.allocFileNum(), logNum, flushed, db.nextFile.Load(), db.current)
	if err != nil {
		return err
	}
	m.logNum, m.flushedSeq = old.logNum, old.flushedSeq
	db.manifest = m
	_ = old.w.Close()
	_ = db.fs.Remove(filepath.Join(db.dir, manifestName(old.num)))
	return nil
}
