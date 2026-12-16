package lsm

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

var errInjected = errors.New("injected fault")

// powerCut returns a hook that lets n mutating operations through and then fails
// every one after that, as if the machine had died.
func powerCut(n int) vfs.Hook {
	return func(vfs.Op, string) error {
		if n == 0 {
			return errInjected
		}
		n--
		return nil
	}
}

// workload writes numbered batches until one fails. Batch i overwrites and
// deletes keys of earlier batches, so every prefix of the sequence leaves a
// different state. It returns how many batches were acknowledged.
func workload(db *DB, batches int) (acked int) {
	for i := range batches {
		if i%40 == 39 && db.Compact() != nil {
			return i
		}
		if db.Write(workloadBatch(i)) != nil {
			return i
		}
	}
	return batches
}

func workloadBatch(i int) *Batch {
	b := &Batch{}
	b.Put([]byte("last"), fmt.Append(nil, i))
	b.Put(fmt.Appendf(nil, "key-%02d", i%37), fmt.Appendf(nil, "%d-%s", i, strings.Repeat("x", i%50)))
	b.Delete(fmt.Appendf(nil, "key-%02d", (i*7)%37))
	return b
}

// stateAfter computes what the database must hold after the first n batches.
func stateAfter(t testing.TB, n int) map[string]string {
	t.Helper()
	fsys := vfs.NewMem()
	db := mustOpen(t, "db", Options{fs: fsys})
	defer db.Close()
	for i := range n {
		check(t, db.Write(workloadBatch(i)))
	}
	_, state := dump(t, db, IterOptions{})
	return state
}

// TestCrashAtEveryOperation cuts the power at each file-system operation of a
// workload in turn, reopens what is left on disk, and checks that the result is
// exactly the state after some prefix of the batches. With syncing on, that
// prefix must include every acknowledged batch.
//
// Recovery gets the same treatment: the power is cut again while it runs.
func TestCrashAtEveryOperation(t *testing.T) {
	const batches = 120
	expected := make([]map[string]string, batches+1)
	for n := range expected {
		expected[n] = stateAfter(t, n)
	}
	stride := 1
	if testing.Short() {
		stride = 11
	}

	for _, noSync := range []bool{false, true} {
		t.Run(fmt.Sprint("nosync=", noSync), func(t *testing.T) {
			opts := func(fsys *vfs.Mem) Options {
				o := tinyOptions(fsys)
				o.MemtableSize = 1 << 10
				o.NoSync = noSync
				return o
			}
			crashes, torn := 0, 0
			for cut := 0; ; cut += stride {
				rng := rand.New(rand.NewPCG(uint64(cut), 9))
				disk := vfs.NewMem()
				disk.SetHook(powerCut(cut))
				acked, finished := 0, false
				if db, err := Open("db", opts(disk)); err == nil {
					acked = workload(db, batches)
					finished = acked == batches
					_ = db.Close()
				}
				disk = disk.Crash(rng)

				// Crash a few more times during recovery itself.
				for range rng.IntN(3) {
					disk.SetHook(powerCut(rng.IntN(25)))
					if db, err := Open("db", opts(disk)); err == nil {
						_ = db.Close()
					} else if !errors.Is(err, errInjected) {
						t.Fatalf("cut %d: recovery failed by itself: %v", cut, err)
					}
					disk = disk.Crash(rng)
				}

				db, err := Open("db", opts(disk))
				if err != nil {
					t.Fatalf("cut %d: reopen: %v", cut, err)
				}
				check(t, db.Verify())
				_, got := dump(t, db, IterOptions{})
				survived := 0
				if last, ok := got["last"]; ok {
					fmt.Sscan(last, &survived)
					survived++
				}
				if !maps.Equal(got, expected[survived]) {
					t.Fatalf("cut %d: the state is not that after %d batches", cut, survived)
				}
				if !noSync && survived < acked {
					t.Fatalf("cut %d: %d batches acknowledged, only %d survived", cut, acked, survived)
				}
				if db.Stats().Recovery.TornBytes > 0 {
					torn++
				}
				// The recovered database must be fully usable.
				check(t, db.Put([]byte("after"), []byte("crash")))
				check(t, db.Close())
				db = mustOpen(t, "db", opts(disk))
				wantValue(t, db, "after", "crash")
				check(t, db.Close())

				if finished {
					break
				}
				crashes++
			}
			t.Logf("survived %d crash points, %d with a torn log", crashes, torn)
		})
	}
}

// TestConcurrentCrash cuts the power while several writers share commits. Each
// writer's acknowledged writes must all be there.
func TestConcurrentCrash(t *testing.T) {
	for cut := 20; cut < 600; cut += 23 {
		disk := vfs.NewMem()
		db := mustOpen(t, "db", tinyOptions(disk))
		disk.SetHook(powerCut(cut))
		var acked [4]int
		var wg waitGroup
		for w := range acked {
			wg.Go(func() {
				for db.Put(fmt.Appendf(nil, "%d/%05d", w, acked[w]), []byte("some value")) == nil {
					acked[w]++
				}
			})
		}
		wg.Wait()
		_ = db.Close()

		db = mustOpen(t, "db", tinyOptions(disk.Crash(rand.New(rand.NewPCG(uint64(cut), 3)))))
		for w, n := range acked {
			for i := range n {
				wantValue(t, db, fmt.Sprintf("%d/%05d", w, i), "some value")
			}
		}
		check(t, db.Close())
	}
}

// A single failed operation must stop writes for good, even if the disk works
// again afterwards, while reads keep working.
func TestWriteFailureIsSticky(t *testing.T) {
	for _, op := range []vfs.Op{vfs.OpWrite, vfs.OpSync} {
		for _, suffix := range []string{".log", ".sst", "MANIFEST"} {
			t.Run(string(op)+" "+suffix, func(t *testing.T) {
				fsys := vfs.NewMem()
				db := mustOpen(t, "db", tinyOptions(fsys))
				check(t, db.Put([]byte("safe"), []byte("yes")))
				failed := false
				fsys.SetHook(func(got vfs.Op, name string) error {
					if got == op && strings.Contains(name, suffix) && !failed {
						failed = true
						return errInjected
					}
					return nil
				})
				var err error
				for i := 0; err == nil && i < 10_000; i++ {
					err = db.Put(fmt.Append(nil, i), []byte("some value"))
				}
				if !errors.Is(err, ErrReadOnly) || !errors.Is(err, errInjected) {
					t.Fatalf("write error = %v", err)
				}
				if err := db.Put([]byte("again"), nil); !errors.Is(err, ErrReadOnly) {
					t.Fatalf("write after a failure: %v", err)
				}
				wantValue(t, db, "safe", "yes")
				if err := db.Close(); !errors.Is(err, errInjected) {
					t.Errorf("Close hides the failure: %v", err)
				}
				db = mustOpen(t, "db", tinyOptions(fsys))
				wantValue(t, db, "safe", "yes")
				check(t, db.Put([]byte("again"), nil))
				check(t, db.Close())
			})
		}
	}
}

// TestBitRotIsReported flips bits all over a closed database. Every flip must
// lead to an error, or have no effect on the data.
func TestBitRotIsReported(t *testing.T) {
	original := vfs.NewMem()
	db := mustOpen(t, "db", tinyOptions(original))
	for i := range 60 {
		check(t, db.Write(workloadBatch(i)))
	}
	check(t, db.Compact())
	for i := range 5 { // left in the log
		check(t, db.Write(workloadBatch(60+i)))
	}
	check(t, db.Close())
	// With everything synced, a "crash" is an exact copy.
	check(t, original.SyncDir("db"))
	rng := rand.New(rand.NewPCG(1, 1))

	want := stateAfter(t, 65)
	beforeLast := stateAfter(t, 64)
	names, err := original.List("db")
	check(t, err)

	for _, name := range names {
		path := filepath.Join("db", name)
		data, err := vfs.ReadFile(original, path)
		check(t, err)
		detected := 0
		for offset := 0; offset < len(data); offset += 1 + len(data)/150 {
			fsys := original.Crash(rng)
			fsys.Corrupt(path, offset, 1<<(offset%8))
			got, err := readAll(fsys)
			switch {
			case errors.Is(err, ErrCorrupt):
				detected++
			case err != nil:
				detected++ // e.g. CURRENT names a manifest that does not exist
			case maps.Equal(got, want):
			case strings.HasSuffix(name, ".log") && maps.Equal(got, beforeLast):
				// Damage to the very last record looks like a torn write.
			default:
				t.Fatalf("%s: flipping a bit at %d silently changed the data", name, offset)
			}
		}
		t.Logf("%s: %d bytes, %d flips detected", name, len(data), detected)
	}
}

func readAll(fsys vfs.FS) (map[string]string, error) {
	db, err := Open("db", tinyOptions(fsys))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	it, err := db.NewIterator(IterOptions{})
	if err != nil {
		return nil, err
	}
	defer it.Close()
	all := map[string]string{}
	for it.First(); it.Valid(); it.Next() {
		all[string(it.Key())] = string(it.Value())
	}
	return all, it.Err()
}

func TestMissingFilesAreReported(t *testing.T) {
	for _, target := range []string{".sst", "MANIFEST-", currentName} {
		fsys := vfs.NewMem()
		db := mustOpen(t, "db", tinyOptions(fsys))
		check(t, db.Put([]byte("k"), []byte("v")))
		check(t, db.Flush())
		check(t, db.Close())
		names, err := fsys.List("db")
		check(t, err)
		for _, name := range names {
			if strings.Contains(name, target) {
				check(t, fsys.Remove(filepath.Join("db", name)))
			}
		}
		if db, err := Open("db", tinyOptions(fsys)); err == nil {
			db.Close()
			t.Errorf("Open succeeded without %s", target)
		}
	}
}
