package vfs

import (
	"bytes"
	"errors"
	"io/fs"
	"math/rand/v2"
	"testing"
)

func must(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, f File, s string) {
	t.Helper()
	if _, err := f.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
}

// The crash tests are only as good as this model, so check that it both keeps
// what it must and loses what it may.
func TestCrashKeepsOnlyWhatWasSynced(t *testing.T) {
	m := NewMem()
	f, err := m.Create("a")
	must(t, err)
	write(t, f, "durable")
	must(t, f.Sync(), m.SyncDir("."))
	write(t, f, "-volatile")
	g, err := m.Create("b")
	must(t, err)
	write(t, g, "x")
	must(t, g.Sync()) // synced contents, but the directory entry is not

	outcomes := map[string]bool{}
	for seed := range uint64(300) {
		after := m.Crash(rand.New(rand.NewPCG(seed, 0)))
		a, err := ReadFile(after, "a")
		must(t, err)
		if !bytes.HasPrefix(a, []byte("durable")) {
			t.Fatalf("lost synced data: %q", a)
		}
		b, err := ReadFile(after, "b")
		switch {
		case errors.Is(err, fs.ErrNotExist):
			outcomes["b lost"] = true
		case string(b) == "x":
			outcomes["b kept"] = true
		default:
			t.Fatalf("b = %q, %v", b, err)
		}
		switch {
		case string(a) == "durable":
			outcomes["tail lost"] = true
		case string(a) == "durable-volatile":
			outcomes["tail kept"] = true
		case bytes.IndexByte(a, 0) >= 0:
			outcomes["hole"] = true
		default:
			outcomes["tail cut"] = true
		}
	}
	if len(outcomes) != 6 {
		t.Errorf("the model only produced %v", outcomes)
	}
}

func TestRenameIsAtomicAcrossCrash(t *testing.T) {
	m := NewMem()
	for _, name := range []string{"cur", "tmp"} {
		f, err := m.Create(name)
		must(t, err)
		write(t, f, name)
		must(t, f.Sync())
	}
	must(t, m.SyncDir("."), m.Rename("tmp", "cur"))
	seen := map[string]bool{}
	for seed := range uint64(50) {
		got, err := ReadFile(m.Crash(rand.New(rand.NewPCG(seed, 0))), "cur")
		must(t, err)
		seen[string(got)] = true
	}
	if len(seen) != 2 || !seen["cur"] || !seen["tmp"] {
		t.Errorf("saw %v, want either the old or the new file", seen)
	}
}

func TestLockIsExclusive(t *testing.T) {
	for name, fsys := range map[string]FS{"mem": NewMem(), "os": OS{}} {
		path := t.TempDir() + "/LOCK"
		l, err := fsys.Lock(path)
		must(t, err)
		if _, err := fsys.Lock(path); !errors.Is(err, ErrLocked) {
			t.Errorf("%s: second lock: %v", name, err)
		}
		must(t, l.Close())
		l, err = fsys.Lock(path)
		must(t, err, l.Close())
	}
}
