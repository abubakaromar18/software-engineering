package skiplist

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

func TestOrderAndSeek(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	l := New()
	if it := l.NewIterator(); it.Valid() {
		t.Fatal("a new iterator is positioned")
	}
	var want []base.Key
	for seq := range uint64(2000) {
		k := base.MakeKey(fmt.Append(nil, rng.IntN(300)), seq, base.KindSet)
		l.Insert(k, binary.AppendUvarint(nil, seq))
		want = append(want, k)
	}
	slices.SortFunc(want, base.Compare)

	it, i := l.NewIterator(), 0
	for it.First(); it.Valid(); it.Next() {
		if base.Compare(it.Key(), want[i]) != 0 {
			t.Fatalf("entry %d is %s@%d", i, it.Key().User, it.Key().Seq())
		}
		if seq, _ := binary.Uvarint(it.Value()); seq != it.Key().Seq() {
			t.Fatalf("entry %d has the wrong value", i)
		}
		i++
	}
	if i != len(want) {
		t.Fatalf("iterated over %d of %d", i, len(want))
	}
	for range 1000 {
		target := base.SeekKey(fmt.Append(nil, rng.IntN(400)), rng.Uint64N(2500))
		pos, _ := slices.BinarySearchFunc(want, target, base.Compare)
		it.SeekGE(target)
		if it.Valid() != (pos < len(want)) || it.Valid() && base.Compare(it.Key(), want[pos]) != 0 {
			t.Fatalf("SeekGE(%s@%d) is wrong", target.User, target.Seq())
		}
	}
}

// Readers must see every entry inserted before they started, in order, while
// the writer carries on. Meant to be run with -race.
func TestReadersDuringWrites(t *testing.T) {
	l := New()
	var wg sync.WaitGroup
	inserted := make(chan int)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for atLeast := range inserted {
				it, n := l.NewIterator(), 0
				var last base.Key
				for it.First(); it.Valid(); it.Next() {
					if n > 0 && base.Compare(last, it.Key()) >= 0 {
						t.Error("out of order")
					}
					last = it.Key()
					n++
				}
				if n < atLeast {
					t.Errorf("saw %d entries, at least %d were there", n, atLeast)
				}
			}
		}()
	}
	for i := range 5000 {
		l.Insert(base.MakeKey(fmt.Append(nil, i*7919%5000), uint64(i), base.KindSet), nil)
		if i%100 == 0 {
			inserted <- i + 1
		}
	}
	close(inserted)
	wg.Wait()
}
