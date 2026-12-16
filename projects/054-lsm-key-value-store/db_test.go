package lsm

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// tinyOptions makes every structure small, so that a few hundred writes already
// exercise flushes, several levels and stalls.
func tinyOptions(fsys vfs.FS) Options {
	return Options{
		MemtableSize:        2 << 10,
		BlockSize:           128,
		CacheSize:           4 << 10,
		L0CompactionTrigger: 2,
		L0StopTrigger:       4,
		BaseLevelSize:       4 << 10,
		LevelMultiplier:     3,
		TableSize:           1 << 10,
		fs:                  fsys,
	}
}

func mustOpen(t testing.TB, dir string, opts Options) *DB {
	t.Helper()
	db, err := Open(dir, opts)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return db
}

// waitGroup adds the Go method that sync.WaitGroup gained in Go 1.25.
type waitGroup struct{ sync.WaitGroup }

func (wg *waitGroup) Go(f func()) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		f()
	}()
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type reader interface {
	Get(key []byte) ([]byte, error)
	NewIterator(opts IterOptions) (*Iterator, error)
}

func wantValue(t testing.TB, r reader, key, want string) {
	t.Helper()
	if got, err := r.Get([]byte(key)); err != nil || string(got) != want {
		t.Fatalf("Get(%q) = %q, %v; want %q", key, got, err, want)
	}
}

func wantMissing(t testing.TB, r reader, key string) {
	t.Helper()
	if got, err := r.Get([]byte(key)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(%q) = %q, %v; want ErrNotFound", key, got, err)
	}
}

func dump(t testing.TB, r reader, opts IterOptions) (keys []string, all map[string]string) {
	t.Helper()
	it, err := r.NewIterator(opts)
	check(t, err)
	defer it.Close()
	all = map[string]string{}
	for it.First(); it.Valid(); it.Next() {
		keys = append(keys, string(it.Key()))
		all[string(it.Key())] = string(it.Value())
	}
	check(t, it.Err())
	if !slices.IsSorted(keys) || len(keys) != len(all) {
		t.Fatalf("scan is unsorted or has duplicates: %q", keys)
	}
	return keys, all
}

func TestBasicOperations(t *testing.T) {
	db := mustOpen(t, t.TempDir(), Options{})
	wantMissing(t, db, "a")
	check(t, db.Put([]byte("a"), []byte("1")))
	check(t, db.Put([]byte("a"), []byte("2")))
	check(t, db.Put([]byte("empty"), nil))
	check(t, db.Put(nil, []byte("the empty key")))
	wantValue(t, db, "a", "2")
	wantValue(t, db, "empty", "")
	wantValue(t, db, "", "the empty key")
	check(t, db.Delete([]byte("a")))
	check(t, db.Delete([]byte("never existed")))
	wantMissing(t, db, "a")

	check(t, db.Compact())
	wantMissing(t, db, "a")
	wantValue(t, db, "", "the empty key")

	check(t, db.Close())
	if _, err := db.Get([]byte("a")); !errors.Is(err, ErrClosed) {
		t.Errorf("Get after Close: %v", err)
	}
	if err := db.Put([]byte("a"), nil); !errors.Is(err, ErrClosed) {
		t.Errorf("Put after Close: %v", err)
	}
	if err := db.Close(); !errors.Is(err, ErrClosed) {
		t.Errorf("second Close: %v", err)
	}
}

func TestValuesAreIsolatedFromCallers(t *testing.T) {
	db := mustOpen(t, "db", tinyOptions(vfs.NewMem()))
	defer db.Close()
	key, value := []byte("key"), []byte("value")
	check(t, db.Put(key, value))
	key[0], value[0] = 'X', 'X'
	got, err := db.Get([]byte("key"))
	check(t, err)
	got[0] = 'Y'
	wantValue(t, db, "key", "value")
}

func TestBatch(t *testing.T) {
	db := mustOpen(t, "db", tinyOptions(vfs.NewMem()))
	defer db.Close()
	check(t, db.Put([]byte("old"), []byte("x")))

	var b Batch
	check(t, db.Write(&b)) // empty
	b.Put([]byte("k"), []byte("first"))
	b.Put([]byte("k"), []byte("last"))
	b.Delete([]byte("old"))
	check(t, db.Write(&b))
	wantValue(t, db, "k", "last")
	wantMissing(t, db, "old")

	b.Reset()
	b.Put([]byte("good"), nil)
	b.Put(make([]byte, MaxKeySize+1), nil)
	if err := db.Write(&b); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized key: %v", err)
	}
	wantMissing(t, db, "good")
}

func TestPrefixRange(t *testing.T) {
	db := mustOpen(t, "db", tinyOptions(vfs.NewMem()))
	defer db.Close()
	for _, k := range []string{"a", "b", "b\x00", "b\xff", "b\xff\xff", "c", "\xff", "\xff\xff", "\xff\xffz"} {
		check(t, db.Put([]byte(k), nil))
	}
	for prefix, want := range map[string][]string{
		"b":        {"b", "b\x00", "b\xff", "b\xff\xff"},
		"b\xff":    {"b\xff", "b\xff\xff"},
		"\xff\xff": {"\xff\xff", "\xff\xffz"},
		"zz":       nil,
	} {
		if got, _ := dump(t, db, PrefixRange([]byte(prefix))); !slices.Equal(got, want) {
			t.Errorf("prefix %q: got %q, want %q", prefix, got, want)
		}
	}
}

// TestAgainstModel runs random operations against the database and a plain map,
// with snapshots, flushes, compactions and reopens mixed in.
func TestAgainstModel(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewPCG(seed, 1))
			opts := tinyOptions(vfs.NewMem())
			db := mustOpen(t, "db", opts)
			model := map[string]string{}
			type frozen struct {
				snap  *Snapshot
				state map[string]string
			}
			var snaps []frozen
			randomKey := func() string { return fmt.Sprintf("key-%03d", rng.IntN(300)) }

			verify := func(r reader, want map[string]string) {
				t.Helper()
				for range 20 {
					if k := randomKey(); want[k] != "" {
						wantValue(t, r, k, want[k])
					} else {
						wantMissing(t, r, k)
					}
				}
				if _, got := dump(t, r, IterOptions{}); !maps.Equal(got, want) {
					t.Fatalf("full scan has %d entries that differ from the model's %d", len(got), len(want))
				}
				lo, hi := randomKey(), randomKey()
				inRange := maps.Clone(want)
				maps.DeleteFunc(inRange, func(k, _ string) bool { return k < lo || k >= hi })
				if _, got := dump(t, r, IterOptions{Lower: []byte(lo), Upper: []byte(hi)}); !maps.Equal(got, inRange) {
					t.Fatalf("scan of [%s, %s) differs from the model", lo, hi)
				}
			}

			for step := range 4000 {
				switch p := rng.IntN(1000); {
				case p < 980:
					var b Batch
					for range 1 + rng.IntN(4) {
						k := randomKey()
						if rng.IntN(3) == 0 {
							b.Delete([]byte(k))
							delete(model, k)
						} else {
							v := fmt.Sprintf("%d-%s", step, strings.Repeat("v", rng.IntN(60)))
							b.Put([]byte(k), []byte(v))
							model[k] = v
						}
					}
					check(t, db.Write(&b))
				case p < 985:
					verify(db, model)
				case p < 990 && len(snaps) < 5:
					s, err := db.Snapshot()
					check(t, err)
					snaps = append(snaps, frozen{s, maps.Clone(model)})
				case p < 994 && len(snaps) > 0:
					i := rng.IntN(len(snaps))
					verify(snaps[i].snap, snaps[i].state)
					snaps[i].snap.Release()
					snaps = slices.Delete(snaps, i, i+1)
				case p < 996:
					check(t, db.Flush())
				case p < 998:
					check(t, db.Compact())
				default:
					check(t, db.Verify())
					check(t, db.Close())
					snaps = nil // snapshots end with the DB
					db = mustOpen(t, "db", opts)
				}
			}
			for _, s := range snaps {
				verify(s.snap, s.state)
			}
			verify(db, model)
			check(t, db.Verify())
			check(t, db.Close())
		})
	}
}

func TestCompactReclaimsDeletedData(t *testing.T) {
	fsys := vfs.NewMem()
	db := mustOpen(t, "db", tinyOptions(fsys))
	defer db.Close()
	for i := range 500 {
		check(t, db.Put(fmt.Appendf(nil, "%04d", i), []byte("value")))
	}
	snap, err := db.Snapshot()
	check(t, err)
	for i := range 500 {
		check(t, db.Delete(fmt.Appendf(nil, "%04d", i)))
	}

	check(t, db.Compact())
	if keys, _ := dump(t, snap, IterOptions{}); len(keys) != 500 {
		t.Fatalf("snapshot sees %d of 500 keys after compaction", len(keys))
	}
	if keys, _ := dump(t, db, IterOptions{}); len(keys) != 0 {
		t.Fatalf("%d deleted keys are back", len(keys))
	}

	snap.Release()
	check(t, db.Compact())
	if levels := db.Stats().Levels; levels != [numLevels]LevelStats{} {
		t.Errorf("tables remain in an empty database: %+v", levels)
	}
	names, err := fsys.List("db")
	check(t, err)
	if i := slices.IndexFunc(names, func(n string) bool { return strings.HasSuffix(n, ".sst") }); i >= 0 {
		t.Errorf("table files remain: %q", names)
	}
}

func TestIteratorOutlivesCompactionAndClose(t *testing.T) {
	fsys := vfs.NewMem()
	db := mustOpen(t, "db", tinyOptions(fsys))
	for i := range 300 {
		check(t, db.Put(fmt.Appendf(nil, "%04d", i), []byte("before")))
	}
	it, err := db.NewIterator(IterOptions{})
	check(t, err)
	it.First()
	for i := range 300 {
		check(t, db.Put(fmt.Appendf(nil, "%04d", i), []byte("after")))
	}
	check(t, db.Compact())
	check(t, db.Close())

	n := 0
	for ; it.Valid(); it.Next() {
		if string(it.Value()) != "before" {
			t.Fatalf("iterator sees a later write to %s", it.Key())
		}
		n++
	}
	if it.Err() != nil || n != 300 {
		t.Fatalf("iterated over %d entries, err %v", n, it.Err())
	}
	countTables := func() (n int) {
		names, err := fsys.List("db")
		check(t, err)
		for _, name := range names {
			if strings.HasSuffix(name, ".sst") {
				n++
			}
		}
		return n
	}
	pinned := countTables()
	it.Close()
	it.Close()
	if countTables() >= pinned {
		t.Error("closing the iterator did not release replaced tables")
	}
}

// TestConcurrentUse checks, under -race, that every scan sees whole batches:
// each batch writes the same value to all keys.
func TestConcurrentUse(t *testing.T) {
	opts := tinyOptions(vfs.NewMem())
	opts.MemtableSize = 8 << 10
	db := mustOpen(t, "db", opts)
	const keys, writers, batches = 20, 4, 300
	var writing, reading waitGroup
	stop := make(chan struct{})
	write := func(value string) {
		var b Batch
		for k := range keys {
			b.Put(fmt.Appendf(nil, "shared-%02d", k), []byte(value))
		}
		if err := db.Write(&b); err != nil {
			t.Error(err)
		}
	}
	write("initial")

	for w := range writers {
		writing.Go(func() {
			for i := range batches {
				write(fmt.Sprintf("%d/%d", w, i))
				own := fmt.Appendf(nil, "own-%d", w)
				if err := db.Put(own, fmt.Append(nil, i)); err != nil {
					t.Error(err)
				}
				if got, err := db.Get(own); err != nil || string(got) != fmt.Sprint(i) {
					t.Errorf("writer %d cannot read its own write: %q, %v", w, got, err)
				}
			}
		})
	}
	for range 3 {
		reading.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				it, err := db.NewIterator(PrefixRange([]byte("shared-")))
				if err != nil {
					t.Error(err)
					return
				}
				n, value := 0, ""
				for it.First(); it.Valid(); it.Next() {
					if n == 0 {
						value = string(it.Value())
					} else if string(it.Value()) != value {
						t.Errorf("torn batch: %q and %q", value, it.Value())
					}
					n++
				}
				if n != keys || it.Err() != nil {
					t.Errorf("scan saw %d keys, err %v", n, it.Err())
				}
				it.Close()
			}
		})
	}
	reading.Go(func() {
		for range 5 {
			if err := errors.Join(db.Compact(), db.Verify()); err != nil {
				t.Error(err)
			}
		}
	})
	writing.Wait()
	close(stop)
	reading.Wait()
	check(t, db.Verify())
	check(t, db.Close())
}

func TestGroupCommitSharesSyncs(t *testing.T) {
	fsys := vfs.NewMem()
	db := mustOpen(t, "db", Options{fs: fsys})
	defer db.Close()

	// Hold the first commit inside its fsync until the others are all queued.
	// They must then be committed together.
	syncing, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	fsys.SetHook(func(op vfs.Op, _ string) error {
		if op == vfs.OpSync {
			once.Do(func() { close(syncing); <-release })
		}
		return nil
	})
	var wg waitGroup
	wg.Go(func() {
		if err := db.Put([]byte("first"), nil); err != nil {
			t.Error(err)
		}
	})
	<-syncing
	const others = 50
	var started sync.WaitGroup
	for i := range others {
		started.Add(1)
		wg.Go(func() {
			started.Done()
			if err := db.Put(fmt.Append(nil, i), nil); err != nil {
				t.Error(err)
			}
		})
	}
	started.Wait()
	time.Sleep(50 * time.Millisecond) // let them reach the channel
	close(release)
	wg.Wait()
	s := db.Stats()
	if s.Batches != others+1 || s.Groups > others/2 {
		t.Errorf("%d batches took %d groups; expected far fewer", s.Batches, s.Groups)
	}
}

func TestOpenErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(filepath.Join(dir, "none"), Options{MustExist: true}); !errors.Is(err, ErrNoDatabase) {
		t.Errorf("MustExist: %v", err)
	}
	db := mustOpen(t, dir, Options{})
	if _, err := Open(dir, Options{}); !errors.Is(err, ErrLocked) {
		t.Errorf("second Open: %v", err)
	}
	check(t, db.Close())
	for _, bad := range []Options{{MemtableSize: -1}, {LevelMultiplier: 1}, {L0CompactionTrigger: 5, L0StopTrigger: 4}} {
		if _, err := Open(dir, bad); err == nil {
			t.Errorf("Open accepted %+v", bad)
		}
	}
	check(t, mustOpen(t, dir, Options{MustExist: true}).Close())
}

func TestRealFilesSurviveReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "db")
	opts := tinyOptions(vfs.OS{})
	opts.NoSync = true
	want := map[string]string{}
	for round := range 5 {
		db := mustOpen(t, dir, opts)
		for i := range 400 {
			k, v := fmt.Sprintf("%05d", i*(round+1)), fmt.Sprint(round, i)
			check(t, db.Put([]byte(k), []byte(v)))
			want[k] = v
		}
		check(t, db.Close())
	}
	db := mustOpen(t, dir, opts)
	defer db.Close()
	if _, got := dump(t, db, IterOptions{}); !maps.Equal(got, want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	check(t, db.Verify())

	// Nothing but live files may be left in the directory.
	tables := 0
	for _, l := range db.Stats().Levels {
		tables += l.Tables
	}
	check(t, db.Compact())
	entries, err := os.ReadDir(dir)
	check(t, err)
	after := 0
	for _, l := range db.Stats().Levels {
		after += l.Tables
	}
	if got, want := len(entries), after+4; got != want { // CURRENT, LOCK, manifest, log
		t.Errorf("%d files on disk, want %d (had %d tables)", got, want, tables)
	}
}

// Short sessions each leave an L0 table behind. Open must not let them pile up.
func TestManyShortSessions(t *testing.T) {
	opts := tinyOptions(vfs.NewMem())
	for i := range 60 {
		db := mustOpen(t, "db", opts)
		if n := db.Stats().Levels[0].Tables; n >= opts.L0StopTrigger {
			t.Fatalf("session %d starts with %d L0 tables", i, n)
		}
		check(t, db.Put(fmt.Append(nil, i), nil))
		check(t, db.Close())
	}
	db := mustOpen(t, "db", opts)
	defer db.Close()
	if keys, _ := dump(t, db, IterOptions{}); len(keys) != 60 {
		t.Fatalf("%d of 60 keys left", len(keys))
	}
}

func TestManifestIsRewrittenWhenLong(t *testing.T) {
	fsys := vfs.NewMem()
	db := mustOpen(t, "db", tinyOptions(fsys))
	before := db.manifest.num
	db.manifestMu.Lock()
	for db.manifest.w.Size() <= maxManifestSize { // pad it with no-op edits
		check(t, db.manifest.append(versionEdit{}, db.nextFile.Load()))
	}
	db.manifestMu.Unlock()
	check(t, db.Put([]byte("k"), []byte("v")))
	check(t, db.Flush())
	if db.manifest.num == before || db.manifest.w.Size() > 10_000 {
		t.Error("the manifest was not rewritten")
	}
	check(t, db.Put([]byte("k2"), []byte("v2")))
	check(t, db.Close())
	db = mustOpen(t, "db", tinyOptions(fsys))
	defer db.Close()
	wantValue(t, db, "k", "v")
	wantValue(t, db, "k2", "v2")
}

func TestLevelShape(t *testing.T) {
	db := mustOpen(t, "db", tinyOptions(vfs.NewMem()))
	defer db.Close()
	rng := rand.New(rand.NewPCG(7, 7))
	value := bytes.Repeat([]byte("x"), 50)
	for range 5000 {
		check(t, db.Put(fmt.Appendf(nil, "%06d", rng.IntN(100_000)), value))
	}
	check(t, db.Flush())
	db.mu.Lock()
	for db.compactionNeeded(db.current) {
		db.changed.Wait()
	}
	v := db.current
	v.ref()
	db.mu.Unlock()
	defer v.unref()
	for level := range numLevels - 1 {
		if s := db.levelScore(v, level); s >= 1 {
			t.Errorf("L%d is at %.2f of its limit", level, s)
		}
	}
	if len(v.levels[3]) == 0 {
		t.Error("the workload was meant to reach L3")
	}
	check(t, db.Verify())
}
