package lsm

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"
)

const benchKeys = 200_000

// benchKey spreads i over the key space, so that inserting in order of i is a
// random insertion order.
func benchKey(i int) []byte {
	return binary.BigEndian.AppendUint64(nil, uint64(i)*0x9e3779b97f4a7c15)
}

func BenchmarkPut(b *testing.B) {
	value := make([]byte, 100)
	for _, noSync := range []bool{false, true} {
		for _, writers := range []int{1, 64} {
			b.Run(fmt.Sprintf("nosync=%v/writers=%d", noSync, writers), func(b *testing.B) {
				db := mustOpen(b, b.TempDir(), Options{NoSync: noSync})
				defer db.Close()
				next := make(chan int, 1024)
				var wg waitGroup
				b.ResetTimer()
				for range writers {
					wg.Go(func() {
						for i := range next {
							if err := db.Put(benchKey(i), value); err != nil {
								b.Error(err)
							}
						}
					})
				}
				for i := range b.N {
					next <- i
				}
				close(next)
				wg.Wait()
				b.StopTimer()
				s := db.Stats()
				b.ReportMetric(float64(s.Batches)/float64(s.Groups), "writes/group")
			})
		}
	}
}

// BenchmarkLoad writes a whole data set in batches and waits for compaction, to
// measure sustained throughput and write amplification.
func BenchmarkLoad(b *testing.B) {
	value := make([]byte, 100)
	for b.Loop() {
		db := mustOpen(b, b.TempDir(), Options{})
		var batch Batch
		for i := range benchKeys * 5 {
			batch.Put(benchKey(i), value)
			if batch.Len() == 100 {
				check(b, db.Write(&batch))
				batch.Reset()
			}
		}
		check(b, db.Flush())
		b.ReportMetric(db.Stats().WriteAmplification(), "write-amp")
		check(b, db.Close())
	}
	b.ReportMetric(float64(b.N)*benchKeys*5/b.Elapsed().Seconds(), "entries/s")
}

func loadedDB(b *testing.B, opts Options) *DB {
	db := mustOpen(b, b.TempDir(), opts)
	var batch Batch
	for i := range benchKeys {
		batch.Put(benchKey(i), make([]byte, 100))
		if batch.Len() == 100 {
			check(b, db.Write(&batch))
			batch.Reset()
		}
	}
	check(b, db.Flush())
	return db
}

func BenchmarkGet(b *testing.B) {
	for _, bloomBits := range []int{10, -1} {
		db := loadedDB(b, Options{BloomBitsPerKey: bloomBits, CacheSize: 64 << 20})
		for _, hit := range []bool{true, false} {
			b.Run(fmt.Sprintf("bloom=%v/hit=%v", bloomBits > 0, hit), func(b *testing.B) {
				offset := 0
				if !hit {
					offset = benchKeys // never inserted
				}
				before := db.Stats().TableProbes
				for b.Loop() {
					_, err := db.Get(benchKey(offset + rand.IntN(benchKeys)))
					if (err == nil) != hit {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(db.Stats().TableProbes-before)/float64(b.N), "tables/op")
			})
		}
		check(b, db.Close())
	}
}

func BenchmarkScan(b *testing.B) {
	db := loadedDB(b, Options{})
	defer db.Close()
	it, err := db.NewIterator(IterOptions{})
	check(b, err)
	defer it.Close()
	for b.Loop() {
		if it.Next(); !it.Valid() {
			check(b, it.Err())
			it.First()
		}
	}
}
