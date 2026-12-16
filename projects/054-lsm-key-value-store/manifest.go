package lsm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/record"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

const (
	currentName = "CURRENT"
	lockName    = "LOCK"
	tempSuffix  = ".tmp"

	// maxManifestSize is when the manifest is rewritten as a single snapshot.
	maxManifestSize = 1 << 20
)

func tableName(num uint64) string    { return fmt.Sprintf("%06d.sst", num) }
func logName(num uint64) string      { return fmt.Sprintf("%06d.log", num) }
func manifestName(num uint64) string { return fmt.Sprintf("MANIFEST-%06d", num) }

type fileKind int

const (
	otherFile fileKind = iota
	tableFile
	logFile
	manifestFile
	tempFile
)

// parseName is the inverse of the naming functions above.
func parseName(name string) (kind fileKind, num uint64) {
	digits := name
	if strings.HasSuffix(name, tempSuffix) {
		return tempFile, 0
	} else if rest, ok := strings.CutSuffix(name, ".sst"); ok {
		kind, digits = tableFile, rest
	} else if rest, ok := strings.CutSuffix(name, ".log"); ok {
		kind, digits = logFile, rest
	} else if rest, ok := strings.CutPrefix(name, "MANIFEST-"); ok {
		kind, digits = manifestFile, rest
	}
	num, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return otherFile, 0
	}
	return kind, num
}

// manifestState is what the manifest says in total: the live tables, and where
// in the write-ahead logs recovery must start.
type manifestState struct {
	levels [numLevels][]tableMeta
	// logNum is the oldest log still needed. Everything up to flushedSeq is in
	// tables, so the first record of that log has sequence number flushedSeq+1.
	logNum     uint64
	flushedSeq uint64
	nextFile   uint64
}

// manifestRecord is one change to the state, stored as JSON in a checksummed
// record. Manifests are small and rarely written, so being able to read one
// while debugging is worth more than a compact encoding.
type manifestRecord struct {
	LogNum     uint64         `json:"log_num"`
	FlushedSeq uint64         `json:"flushed_seq"`
	NextFile   uint64         `json:"next_file"`
	Removed    []removedTable `json:"removed,omitempty"`
	Added      []addedTable   `json:"added,omitempty"`
}

type removedTable struct {
	Level int    `json:"level"`
	Num   uint64 `json:"num"`
}

type addedTable struct {
	Level int `json:"level"`
	tableMeta
}

func (s *manifestState) apply(r manifestRecord) error {
	s.logNum, s.flushedSeq, s.nextFile = r.LogNum, r.FlushedSeq, r.NextFile
	for _, d := range r.Removed {
		if d.Level < 0 || d.Level >= numLevels {
			return base.Corruptf("manifest names level %d", d.Level)
		}
		i := slices.IndexFunc(s.levels[d.Level], func(m tableMeta) bool { return m.Num == d.Num })
		if i < 0 {
			return base.Corruptf("manifest removes table %06d, which is not in L%d", d.Num, d.Level)
		}
		s.levels[d.Level] = slices.Delete(s.levels[d.Level], i, i+1)
	}
	for _, a := range r.Added {
		if a.Level < 0 || a.Level >= numLevels {
			return base.Corruptf("manifest names level %d", a.Level)
		}
		s.levels[a.Level] = append(s.levels[a.Level], a.tableMeta)
	}
	return nil
}

// loadManifest returns the state named by CURRENT. ok is false if there is no
// database in dir.
func loadManifest(fsys vfs.FS, dir string) (state manifestState, ok bool, err error) {
	current, err := vfs.ReadFile(fsys, filepath.Join(dir, currentName))
	if errors.Is(err, fs.ErrNotExist) {
		return state, false, nil
	} else if err != nil {
		return state, false, err
	}
	name := strings.TrimSpace(string(current))
	kind, num := parseName(name)
	if kind != manifestFile {
		return state, false, base.Corruptf("CURRENT holds %q, which is not a manifest name", name)
	}
	data, err := vfs.ReadFile(fsys, filepath.Join(dir, name))
	if err != nil {
		return state, false, fmt.Errorf("lsm: read manifest: %w", err)
	}
	records := 0
	_, err = record.Replay(data, num, func(payload []byte) error {
		records++
		var r manifestRecord
		if err := json.Unmarshal(payload, &r); err != nil {
			return base.Corruptf("manifest record: %v", err)
		}
		return state.apply(r)
	})
	if err == nil && records == 0 {
		// CURRENT is switched only after the first record is durable.
		err = base.Corruptf("%s has no valid records", name)
	}
	return state, err == nil, err
}

// manifest appends state changes to the current manifest file. Callers
// serialize access with DB.manifestMu.
type manifest struct {
	fs         vfs.FS
	dir        string
	num        uint64
	w          *record.Writer
	logNum     uint64
	flushedSeq uint64
}

// createManifest writes a new manifest that starts with the complete state of v,
// then atomically makes it the current one.
func createManifest(fsys vfs.FS, dir string, num, logNum, flushedSeq, nextFile uint64, v *version) (_ *manifest, err error) {
	f, err := fsys.Create(filepath.Join(dir, manifestName(num)))
	if err != nil {
		return nil, err
	}
	m := &manifest{fs: fsys, dir: dir, num: num, w: record.NewWriter(f, num), logNum: logNum, flushedSeq: flushedSeq}
	defer func() {
		if err != nil {
			m.w.Close()
		}
	}()
	var all versionEdit
	for level, tables := range v.levels {
		for _, t := range tables {
			all.added = append(all.added, leveledTable{level, t})
		}
	}
	if err := m.append(all, nextFile); err != nil {
		return nil, err
	}
	// The manifest must be durable before CURRENT can point to it.
	if err := fsys.SyncDir(dir); err != nil {
		return nil, err
	}
	return m, m.makeCurrent()
}

func (m *manifest) makeCurrent() error {
	path := filepath.Join(m.dir, currentName)
	f, err := m.fs.Create(path + tempSuffix)
	if err != nil {
		return err
	}
	_, err = f.Write([]byte(manifestName(m.num) + "\n"))
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := m.fs.Rename(path+tempSuffix, path); err != nil {
		return err
	}
	return m.fs.SyncDir(m.dir)
}

// append durably records an edit. After an error it is unknown whether the edit
// survives a restart, so the database must stop changing its files.
func (m *manifest) append(edit versionEdit, nextFile uint64) error {
	r := manifestRecord{LogNum: m.logNum, FlushedSeq: m.flushedSeq, NextFile: nextFile}
	for _, t := range edit.removed {
		r.Removed = append(r.Removed, removedTable{t.level, t.table.meta.Num})
	}
	for _, t := range edit.added {
		r.Added = append(r.Added, addedTable{t.level, t.table.meta})
	}
	payload, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := m.w.Append(payload); err != nil {
		return err
	}
	return m.w.Sync()
}
