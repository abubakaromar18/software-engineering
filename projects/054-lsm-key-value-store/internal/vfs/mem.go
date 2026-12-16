package vfs

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"sync"
)

// Op names a mutating operation, for fault-injection hooks.
type Op string

// The operations a Hook can intercept.
const (
	OpCreate  Op = "create"
	OpWrite   Op = "write"
	OpSync    Op = "sync"
	OpRename  Op = "rename"
	OpRemove  Op = "remove"
	OpSyncDir Op = "syncdir"
)

// Hook runs before each mutating operation. If it returns an error, the
// operation fails with it. A failed write still appends half of its data, as a
// real one may. Hooks are called one at a time.
type Hook func(op Op, name string) error

// Mem is an in-memory FS that keeps track of what would survive power loss.
// File contents become durable on Sync; directory entries on SyncDir. It
// models a single directory: SyncDir flushes every pending entry change.
type Mem struct {
	mu      sync.Mutex
	files   map[string]*memFile // what running code sees
	durable map[string]*memFile // directory entries on "disk"
	pending []func(map[string]*memFile)
	locks   map[string]bool
	hook    Hook
}

type memFile struct {
	data   []byte
	synced int // length of the durable prefix
}

// NewMem returns an empty in-memory file system.
func NewMem() *Mem {
	return &Mem{files: map[string]*memFile{}, durable: map[string]*memFile{}, locks: map[string]bool{}}
}

// SetHook installs a fault-injection hook, or removes it if h is nil.
func (m *Mem) SetHook(h Hook) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hook = h
}

// Crash returns a new file system holding one possible state of the disk if the
// power had failed now. Everything synced survives. For unsynced work, rng
// decides: directory changes persist up to a random point in their order, and
// unsynced file tails are cut short and may contain zeroed holes, since a
// kernel writes pages back in any order.
func (m *Mem) Crash(rng *rand.Rand) *Mem {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries := maps.Clone(m.durable)
	for _, apply := range m.pending[:rng.IntN(len(m.pending)+1)] {
		apply(entries)
	}
	after := NewMem()
	for name, f := range entries {
		keep := f.synced + rng.IntN(len(f.data)-f.synced+1)
		data := slices.Clone(f.data[:keep])
		if unsynced := data[f.synced:]; len(unsynced) > 0 && rng.IntN(3) == 0 {
			from := rng.IntN(len(unsynced))
			clear(unsynced[from : from+rng.IntN(len(unsynced)-from)+1])
		}
		survivor := &memFile{data: data, synced: len(data)}
		after.files[name] = survivor
		after.durable[name] = survivor
	}
	return after
}

// Corrupt XORs one byte of a file with mask, simulating bit rot.
func (m *Mem) Corrupt(name string, offset int, mask byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.files[name]
	f.data = slices.Clone(f.data)
	f.data[offset] ^= mask
}

func (m *Mem) runHook(op Op, name string) error {
	if m.hook == nil {
		return nil
	}
	return m.hook(op, name)
}

// change applies a directory change now and queues it for durability.
func (m *Mem) change(apply func(map[string]*memFile)) {
	apply(m.files)
	m.pending = append(m.pending, apply)
}

func notExist(op, name string) error {
	return &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
}

// Create implements FS.
func (m *Mem) Create(name string) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.runHook(OpCreate, name); err != nil {
		return nil, err
	}
	f := &memFile{}
	m.change(func(d map[string]*memFile) { d[name] = f })
	return &memHandle{fs: m, name: name, f: f}, nil
}

// Open implements FS.
func (m *Mem) Open(name string) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[name]
	if !ok {
		return nil, notExist("open", name)
	}
	return &memHandle{fs: m, name: name, f: f}, nil
}

// Rename implements FS.
func (m *Mem) Rename(from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.runHook(OpRename, from); err != nil {
		return err
	}
	f, ok := m.files[from]
	if !ok {
		return notExist("rename", from)
	}
	m.change(func(d map[string]*memFile) {
		delete(d, from)
		d[to] = f
	})
	return nil
}

// Remove implements FS.
func (m *Mem) Remove(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.runHook(OpRemove, name); err != nil {
		return err
	}
	if _, ok := m.files[name]; !ok {
		return notExist("remove", name)
	}
	m.change(func(d map[string]*memFile) { delete(d, name) })
	return nil
}

// MkdirAll implements FS. Directories are implicit.
func (m *Mem) MkdirAll(string) error { return nil }

// List implements FS.
func (m *Mem) List(dir string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var names []string
	for name := range m.files {
		if filepath.Dir(name) == filepath.Clean(dir) {
			names = append(names, filepath.Base(name))
		}
	}
	slices.Sort(names)
	return names, nil
}

// SyncDir implements FS.
func (m *Mem) SyncDir(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.runHook(OpSyncDir, dir); err != nil {
		return err
	}
	for _, apply := range m.pending {
		apply(m.durable)
	}
	m.pending = nil
	return nil
}

// Lock implements FS.
func (m *Mem) Lock(name string) (io.Closer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks[name] {
		return nil, ErrLocked
	}
	m.locks[name] = true
	return closerFunc(func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.locks, name)
		return nil
	}), nil
}

type closerFunc func() error

func (c closerFunc) Close() error { return c() }

type memHandle struct {
	fs     *Mem
	name   string
	f      *memFile
	closed bool
}

var errFileClosed = errors.New("file already closed")

func (h *memHandle) Write(p []byte) (int, error) {
	h.fs.mu.Lock()
	defer h.fs.mu.Unlock()
	if h.closed {
		return 0, errFileClosed
	}
	if err := h.fs.runHook(OpWrite, h.name); err != nil {
		half := len(p) / 2
		h.f.data = append(h.f.data, p[:half]...)
		return half, err
	}
	h.f.data = append(h.f.data, p...)
	return len(p), nil
}

func (h *memHandle) ReadAt(p []byte, off int64) (int, error) {
	h.fs.mu.Lock()
	defer h.fs.mu.Unlock()
	if h.closed {
		return 0, errFileClosed
	}
	return bytes.NewReader(h.f.data).ReadAt(p, off)
}

func (h *memHandle) Sync() error {
	h.fs.mu.Lock()
	defer h.fs.mu.Unlock()
	if h.closed {
		return errFileClosed
	}
	if err := h.fs.runHook(OpSync, h.name); err != nil {
		return err
	}
	h.f.synced = len(h.f.data)
	return nil
}

func (h *memHandle) Size() (int64, error) {
	h.fs.mu.Lock()
	defer h.fs.mu.Unlock()
	return int64(len(h.f.data)), nil
}

func (h *memHandle) Close() error {
	h.fs.mu.Lock()
	defer h.fs.mu.Unlock()
	if h.closed {
		return errFileClosed
	}
	h.closed = true
	return nil
}
