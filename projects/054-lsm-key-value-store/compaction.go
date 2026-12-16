package lsm

import (
	"bytes"
	"slices"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

// compaction merges tables from one or more levels into the output level.
//
// The inputs must be closed: every table in an input level, or between it and
// the output, that overlaps the inputs' key range and holds older data than
// them must be an input too. Otherwise old data would end up above newer data.
type compaction struct {
	version *version // referenced for as long as the compaction runs
	inputs  [numLevels][]*table
	output  int
	// full means that the inputs are the whole version. The output can then be
	// above some of the input levels, and nothing is left below it.
	full bool
}

// isBottom reports that no data older than the inputs exists for a user key.
func (c *compaction) isBottom(user []byte) bool {
	return c.full || !c.version.hasKeyBelow(c.output, user)
}

func (c *compaction) inputTables() (all []*table) {
	for _, tables := range c.inputs {
		all = append(all, tables...)
	}
	return all
}

// compactLoop runs compactions whenever a level is over its limit.
func (db *DB) compactLoop() {
	defer db.loops.Done()
	for {
		db.mu.Lock()
		for db.writableLocked() == nil && !db.compactionNeeded(db.current) {
			db.changed.Wait()
		}
		err := db.writableLocked()
		db.mu.Unlock()
		if err != nil {
			return
		}
		if err := db.runCompaction(db.pickCompaction); err != nil {
			return // recorded by db.fail, or the database is closing
		}
	}
}

// Compact flushes the memtable and merges the whole database into one level,
// reclaiming all space held by overwritten and deleted entries that no snapshot
// needs. It blocks until done; reads and writes carry on meanwhile.
func (db *DB) Compact() error {
	if err := db.Flush(); err != nil {
		return err
	}
	return db.runCompaction(db.pickFullCompaction)
}

// levelScore is how full a level is relative to its limit; at 1 it is due.
func (db *DB) levelScore(v *version, level int) float64 {
	if level == 0 {
		// L0 is limited by table count, as every lookup may search all of them.
		return float64(len(v.levels[0])) / float64(db.opts.L0CompactionTrigger)
	}
	return float64(totalSize(v.levels[level])) / db.levelTarget(level)
}

func (db *DB) levelTarget(level int) float64 {
	target := float64(db.opts.BaseLevelSize)
	for range level - 1 {
		target *= float64(db.opts.LevelMultiplier)
	}
	return target
}

// worstLevel returns the level most in need of compaction. The last level has
// nowhere to go, so it never is.
func (db *DB) worstLevel(v *version) (level int, score float64) {
	for l := range numLevels - 1 {
		if s := db.levelScore(v, l); s > score {
			level, score = l, s
		}
	}
	return level, score
}

func (db *DB) compactionNeeded(v *version) bool {
	_, score := db.worstLevel(v)
	return score >= 1
}

// pickCompaction chooses the inputs of the most urgent automatic compaction, or
// nil if there is none. compactMu must be held.
func (db *DB) pickCompaction(v *version) *compaction {
	level, score := db.worstLevel(v)
	if score < 1 {
		return nil
	}
	c := &compaction{version: v, output: level + 1}
	if level == 0 {
		c.inputs[0] = v.levels[0]
	} else {
		// Work through the key space round-robin, so that over time every
		// part of the level is compacted.
		tables := v.levels[level]
		i := slices.IndexFunc(tables, func(t *table) bool {
			return bytes.Compare(t.meta.Smallest, db.compactPos[level]) > 0
		})
		i = max(i, 0)
		c.inputs[level] = tables[i : i+1]
		db.compactPos[level] = tables[i].meta.Largest
	}
	smallest, largest := keyRange(c.inputs[level])
	c.inputs[c.output] = v.overlapping(c.output, smallest, largest)
	return c
}

// pickFullCompaction takes every table, aiming for the highest level that can
// hold all of them.
func (db *DB) pickFullCompaction(v *version) *compaction {
	c := &compaction{version: v, inputs: v.levels, output: 1, full: true}
	all := c.inputTables()
	if len(all) == 0 {
		return nil
	}
	for c.output < numLevels-1 && float64(totalSize(all)) >= db.levelTarget(c.output) {
		c.output++
	}
	return c
}

// runCompaction picks a compaction for the current version and executes it.
func (db *DB) runCompaction(pick func(*version) *compaction) error {
	db.compactMu.Lock()
	defer db.compactMu.Unlock()

	db.mu.RLock()
	if err := db.writableLocked(); err != nil {
		db.mu.RUnlock()
		return err
	}
	v := db.current
	v.ref()
	// Taken together with the version, so every version of a key in the inputs
	// is at or below the newest of these.
	snapshots := db.visibleSnapshots()
	db.mu.RUnlock()
	defer v.unref()

	c := pick(v)
	if c == nil {
		return nil
	}
	if err := db.compact(c, snapshots); err != nil {
		return db.fail("compact", err)
	}
	return nil
}

func (db *DB) compact(c *compaction, snapshots []uint64) error {
	inputs := c.inputTables()
	var edit versionEdit
	for level, tables := range c.inputs {
		for _, t := range tables {
			edit.removed = append(edit.removed, leveledTable{level, t})
		}
	}

	var outputs []*table
	moved := c.isTrivialMove(inputs)
	if moved {
		outputs = inputs
	} else {
		var err error
		outputs, err = db.buildTables(c.iterator(), buildPolicy{
			snapshots: snapshots,
			isBottom:  c.isBottom,
			tableSize: uint64(db.opts.TableSize),
		})
		if err != nil {
			return err
		}
	}
	for _, t := range outputs {
		edit.added = append(edit.added, leveledTable{c.output, t})
	}

	db.manifestMu.Lock()
	defer db.manifestMu.Unlock()
	if err := db.install(edit, nil); err != nil {
		return err
	}
	if moved {
		db.metrics.moves.Add(1)
	} else {
		db.metrics.compactions.Add(1)
		db.metrics.bytesCompacted.Add(uint64(totalSize(outputs)))
	}
	db.log.Debug("compacted", "output_level", c.output, "moved", moved,
		"tables_in", len(inputs), "bytes_in", totalSize(inputs),
		"tables_out", len(outputs), "bytes_out", totalSize(outputs))
	return nil
}

// isTrivialMove reports whether relinking the single input table to the next
// level is enough. A table with tombstones is rewritten if that would be their
// final level, because it is the last chance to drop them. A full compaction
// always rewrites, since its purpose is to reclaim space.
func (c *compaction) isTrivialMove(inputs []*table) bool {
	if c.full || len(inputs) != 1 || len(c.inputs[c.output]) > 0 {
		return false
	}
	if inputs[0].meta.Tombstones == 0 {
		return true
	}
	for level := c.output + 1; level < numLevels; level++ {
		if len(c.version.overlapping(level, inputs[0].meta.Smallest, inputs[0].meta.Largest)) > 0 {
			return true
		}
	}
	return false
}

func (c *compaction) iterator() base.Iterator {
	return newMergingIter(levelIterators(&c.inputs, false))
}

// levelIterators returns iterators that together cover all the given tables.
func levelIterators(levels *[numLevels][]*table, useCache bool) []base.Iterator {
	var its []base.Iterator
	for _, t := range levels[0] { // these may overlap each other
		its = append(its, t.NewIterator(useCache))
	}
	for _, tables := range levels[1:] {
		if len(tables) > 0 {
			its = append(its, &levelIter{tables: tables, useCache: useCache})
		}
	}
	return its
}
