package limiter

import (
	"strconv"
	"testing"
	"time"
)

// Benchmarks use the real clock and a budget large enough that most calls
// take the "allowed" path, measuring the cost of one decision.
//
//	go test -bench . -benchmem ./limiter
func benchLimiter(b *testing.B, algo Algorithm) Limiter {
	b.Helper()
	l, err := New(Config{Algorithm: algo, Rate: Rate{Limit: 1000, Period: time.Second}, Burst: 1000})
	if err != nil {
		b.Fatal(err)
	}
	return l
}

func BenchmarkAllowSingleKey(b *testing.B) {
	for _, algo := range Algorithms {
		b.Run(string(algo), func(b *testing.B) {
			l := benchLimiter(b, algo)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				l.Allow("client")
			}
		})
	}
}

// BenchmarkAllowParallelManyKeys models a server handling many distinct
// clients at once; sharding should keep lock contention low.
func BenchmarkAllowParallelManyKeys(b *testing.B) {
	keys := make([]string, 4096)
	for i := range keys {
		keys[i] = "client-" + strconv.Itoa(i)
	}
	for _, algo := range Algorithms {
		b.Run(string(algo), func(b *testing.B) {
			l := benchLimiter(b, algo)
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				i := 0
				for pb.Next() {
					l.Allow(keys[i&(len(keys)-1)])
					i++
				}
			})
		})
	}
}

// BenchmarkAllowParallelHotKey is the worst case: every goroutine contends
// for the same key and therefore the same shard lock.
func BenchmarkAllowParallelHotKey(b *testing.B) {
	for _, algo := range Algorithms {
		b.Run(string(algo), func(b *testing.B) {
			l := benchLimiter(b, algo)
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					l.Allow("hot")
				}
			})
		})
	}
}
