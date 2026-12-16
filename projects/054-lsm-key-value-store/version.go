package lsm

import (
	"bytes"
	"cmp"
	"path/filepath"
	"slices"
	"sync/atomic"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/bloom"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/sstable"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// numLevels is the number of levels, L0 to L6.
const numLevels = 7

// tableMeta describes a table file; it is what the manifest records. The key
// range is of user keys, and all versions of a user key within one level below
// L0 are in the same table.
type tableMeta struct {
	Num        uint64 `json:"num"`
	Size       uint64 `json:"size"`
	Smallest   []byte `json:"smallest"`
	Largest    []byte `json:"largest"`
	Entries    uint64 `json:"entries"`
	Tombstones uint64 `json:"tombstones,omitempty"`
}

// table is an open table file, counted by the versions that list it.
type table struct {
	*sstable.Reader
	meta tableMeta
	fs   vfs.FS
	path string
	refs atomic.Int32
	// obsolete is set once no future version will list the table, so the file
	// goes away with the last reference.
	obsolete atomic.Bool
}

func (t *table) unref() {
	if t.refs.Add(-1) > 0 {
		return
	}
	// Errors are harmless: nothing reads the file again, and the next Open
	// removes any file the manifest does not list.
	_ = t.Close()
	if t.obsolete.Load() {
		_ = t.fs.Remove(t.path)
	}
}

func (t *table) overlaps(smallest, largest []byte) bool {
	return bytes.Compare(t.meta.Largest, smallest) >= 0 && bytes.Compare(t.meta.Smallest, largest) <= 0
}

// version is an immutable snapshot of which tables make up each level. Readers
// hold a reference, so compaction can replace tables underneath them without
// any coordination.
type version struct {
	refs atomic.Int32
	// levels[0] is ordered newest first and its tables may overlap. Deeper
	// levels are ordered by key and their tables are disjoint.
	levels [numLevels][]*table
}

type leveledTable struct {
	level int
	table *table
}

// versionEdit is the change from one version to the next.
type versionEdit struct {
	added, removed []leveledTable
}

// apply returns a new version, holding one reference for the caller.
func (v *version) apply(edit versionEdit) *version {
	next := &version{}
	next.refs.Store(1)
	for level, tables := range v.levels {
		next.levels[level] = slices.Clone(tables)
	}
	for _, r := range edit.removed {
		next.levels[r.level] = slices.DeleteFunc(next.levels[r.level], func(t *table) bool { return t == r.table })
	}
	for _, a := range edit.added {
		next.levels[a.level] = append(next.levels[a.level], a.table)
	}
	slices.SortFunc(next.levels[0], func(a, b *table) int { return cmp.Compare(b.meta.Num, a.meta.Num) })
	for _, tables := range next.levels[1:] {
		slices.SortFunc(tables, func(a, b *table) int { return bytes.Compare(a.meta.Smallest, b.meta.Smallest) })
	}
	for _, tables := range next.levels {
		for _, t := range tables {
			t.refs.Add(1)
		}
	}
	return next
}

func (v *version) ref() { v.refs.Add(1) }

func (v *version) unref() {
	if v.refs.Add(-1) > 0 {
		return
	}
	for _, tables := range v.levels {
		for _, t := range tables {
			t.unref()
		}
	}
}

// get looks a key up from the newest data to the oldest and stops at the first
// version found. Each level's data is newer than that of the levels below.
func (v *version) get(key base.Key, m *metrics) (value []byte, kind base.Kind, found bool, err error) {
	hash := bloom.Hash(key.User)
	probe := func(t *table) bool {
		if !t.MayContain(hash) {
			m.bloomSkips.Add(1)
			return false
		}
		m.tableProbes.Add(1)
		value, kind, found, err = t.Get(key)
		return found || err != nil
	}
	for _, t := range v.levels[0] {
		if t.overlaps(key.User, key.User) && probe(t) {
			return
		}
	}
	for _, tables := range v.levels[1:] {
		i := firstTableEndingAtOrAfter(tables, key.User)
		if i < len(tables) && tables[i].overlaps(key.User, key.User) && probe(tables[i]) {
			return
		}
	}
	return
}

// overlapping returns the tables of a level that intersect a user key range.
func (v *version) overlapping(level int, smallest, largest []byte) []*table {
	var out []*table
	for _, t := range v.levels[level] {
		if t.overlaps(smallest, largest) {
			out = append(out, t)
		}
	}
	return out
}

// hasKeyBelow reports whether a level deeper than level may contain user.
func (v *version) hasKeyBelow(level int, user []byte) bool {
	for _, tables := range v.levels[level+1:] {
		i := firstTableEndingAtOrAfter(tables, user)
		if i < len(tables) && tables[i].overlaps(user, user) {
			return true
		}
	}
	return false
}

// checkDisjoint verifies the invariant that lookups below L0 rely on.
func (v *version) checkDisjoint() error {
	for level, tables := range v.levels[1:] {
		for i := 1; i < len(tables); i++ {
			if bytes.Compare(tables[i-1].meta.Largest, tables[i].meta.Smallest) >= 0 {
				return base.Corruptf("L%d: tables %06d and %06d overlap", level+1, tables[i-1].meta.Num, tables[i].meta.Num)
			}
		}
	}
	return nil
}

func keyRange(tables []*table) (smallest, largest []byte) {
	smallest, largest = tables[0].meta.Smallest, tables[0].meta.Largest
	for _, t := range tables[1:] {
		if bytes.Compare(t.meta.Smallest, smallest) < 0 {
			smallest = t.meta.Smallest
		}
		if bytes.Compare(t.meta.Largest, largest) > 0 {
			largest = t.meta.Largest
		}
	}
	return smallest, largest
}

func totalSize(tables []*table) (size int64) {
	for _, t := range tables {
		size += int64(t.meta.Size)
	}
	return size
}

// openTable opens the file described by meta. It has no references yet.
func (db *DB) openTable(meta tableMeta) (*table, error) {
	path := filepath.Join(db.dir, tableName(meta.Num))
	f, err := db.fs.Open(path)
	if err != nil {
		return nil, err
	}
	r, err := sstable.NewReader(f, meta.Num, db.cache)
	if err == nil && r.Entries() != meta.Entries {
		err = base.Corruptf("table %06d has %d entries, the manifest says %d", meta.Num, r.Entries(), meta.Entries)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return &table{Reader: r, meta: meta, fs: db.fs, path: path}, nil
}

func (v *version) lists(t *table) bool {
	for _, tables := range v.levels {
		if slices.Contains(tables, t) {
			return true
		}
	}
	return false
}
