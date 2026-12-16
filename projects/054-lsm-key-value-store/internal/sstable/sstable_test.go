package sstable

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/bloom"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/cache"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

type entry struct {
	key   base.Key
	value []byte
}

func randomEntries(seed uint64, n int) []entry {
	rng := rand.New(rand.NewPCG(seed, 0))
	entries := make([]entry, n)
	for i := range entries {
		user := fmt.Appendf(nil, "%s%04d", strings.Repeat("p", rng.IntN(4)), rng.IntN(n))
		kind := base.Kind(rng.IntN(2))
		var value []byte
		if kind == base.KindSet {
			value = bytes.Repeat([]byte{byte(i)}, rng.IntN(60))
		}
		entries[i] = entry{base.MakeKey(user, uint64(i), kind), value}
	}
	slices.SortFunc(entries, func(a, b entry) int { return base.Compare(a.key, b.key) })
	return entries
}

func build(t testing.TB, entries []entry) (*vfs.Mem, Summary) {
	t.Helper()
	fsys := vfs.NewMem()
	f, err := fsys.Create("t")
	if err != nil {
		t.Fatal(err)
	}
	w := NewWriter(f, WriterOptions{BlockSize: 200, BloomBitsPerKey: 10})
	for _, e := range entries {
		if err := w.Add(e.key, e.value); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return fsys, summary
}

func open(fsys vfs.FS) (*Reader, error) {
	f, err := fsys.Open("t")
	if err != nil {
		return nil, err
	}
	return NewReader(f, 1, cache.New(1<<20))
}

func TestRoundTrip(t *testing.T) {
	for _, n := range []int{1, 2, 17, 1000} {
		entries := randomEntries(uint64(n), n)
		fsys, summary := build(t, entries)
		r, err := open(fsys)
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := fsys.Open("t"); f != nil {
			if size, _ := f.Size(); uint64(size) != summary.Size {
				t.Errorf("summary size %d, file size %d", summary.Size, size)
			}
		}
		if summary.Entries != uint64(n) || r.Entries() != uint64(n) ||
			!bytes.Equal(summary.Smallest, entries[0].key.User) || !bytes.Equal(summary.Largest, entries[n-1].key.User) {
			t.Errorf("wrong summary: %+v", summary)
		}

		it, i := r.NewIterator(false), 0
		for it.First(); it.Valid(); it.Next() {
			if base.Compare(it.Key(), entries[i].key) != 0 || !bytes.Equal(it.Value(), entries[i].value) {
				t.Fatalf("n=%d: entry %d differs", n, i)
			}
			i++
		}
		if it.Err() != nil || i != n {
			t.Fatalf("n=%d: read %d entries, %v", n, i, it.Err())
		}

		rng := rand.New(rand.NewPCG(5, 5))
		for range 500 {
			target := base.SeekKey(fmt.Appendf(nil, "%s%04d", strings.Repeat("p", rng.IntN(5)), rng.IntN(n+5)), rng.Uint64N(uint64(n)+1))
			pos, _ := slices.BinarySearchFunc(entries, target, func(e entry, k base.Key) int { return base.Compare(e.key, k) })
			it.SeekGE(target)
			if it.Err() != nil || it.Valid() != (pos < n) || it.Valid() && base.Compare(it.Key(), entries[pos].key) != 0 {
				t.Fatalf("n=%d: SeekGE(%s@%d) is wrong", n, target.User, target.Seq())
			}
			wantFound := pos < n && bytes.Equal(entries[pos].key.User, target.User)
			value, kind, found, err := r.Get(target)
			if err != nil || found != wantFound || found && (kind != entries[pos].key.Kind() || !bytes.Equal(value, entries[pos].value)) {
				t.Fatalf("n=%d: Get(%s@%d) is wrong", n, target.User, target.Seq())
			}
			if found && !r.MayContain(bloom.Hash(target.User)) {
				t.Fatal("the filter excludes a key that is present")
			}
		}
	}
}

func TestWriterRejectsMisuse(t *testing.T) {
	f, _ := vfs.NewMem().Create("t")
	w := NewWriter(f, WriterOptions{BlockSize: 100})
	if _, err := w.Finish(); err == nil {
		t.Error("finished an empty table")
	}
	k := base.MakeKey([]byte("b"), 5, base.KindSet)
	if err := w.Add(k, nil); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []base.Key{k, base.MakeKey([]byte("b"), 6, base.KindSet), base.MakeKey([]byte("a"), 9, base.KindSet)} {
		if w.Add(bad, nil) == nil {
			t.Errorf("accepted %s@%d after b@5", bad.User, bad.Seq())
		}
	}
}

// Every byte of the file is covered by a checksum or the magic number.
func TestEveryBitFlipIsDetected(t *testing.T) {
	fsys, summary := build(t, randomEntries(3, 60))
	if err := readAll(fsys); err != nil {
		t.Fatal(err)
	}
	for offset := range int(summary.Size) {
		fsys.Corrupt("t", offset, 0x04)
		if err := readAll(fsys); !errors.Is(err, base.ErrCorrupt) {
			t.Fatalf("flip at %d of %d: %v", offset, summary.Size, err)
		}
		fsys.Corrupt("t", offset, 0x04) // undo
	}
}

func readAll(fsys vfs.FS) error {
	r, err := open(fsys)
	if err != nil {
		return err
	}
	it := r.NewIterator(false)
	for it.First(); it.Valid(); it.Next() {
	}
	return it.Err()
}

// Blocks are checksummed, but the decoder must survive arbitrary input anyway.
func FuzzBlockIter(f *testing.F) {
	var b blockBuilder
	for _, e := range randomEntries(1, 40) {
		b.add(e.key, e.value)
	}
	f.Add(slices.Clone(b.finish()), []byte("p0010"))
	f.Add([]byte{0, 0, 0, 0, 1, 0, 0, 0}, []byte{})
	f.Fuzz(func(t *testing.T, block, seek []byte) {
		it := newBlockIter(block)
		for it.First(); it.Valid(); it.Next() {
			_, _ = it.Key(), it.Value()
		}
		it = newBlockIter(block)
		for it.SeekGE(base.SeekKey(seek, 5)); it.Valid(); it.Next() {
			_, _ = it.Key(), it.Value()
		}
	})
}
