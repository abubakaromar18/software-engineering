package stock

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestReserveIsAllOrNothing(t *testing.T) {
	l := NewLedger()
	_, _ = l.Restock("A", 5)
	_, _ = l.Restock("B", 1)

	err := l.Reserve("o1", []Line{{"A", 2}, {"B", 2}})
	if !errors.Is(err, ErrInsufficient) {
		t.Fatalf("err = %v, want ErrInsufficient", err)
	}
	if l.Available("A") != 5 || l.Available("B") != 1 {
		t.Fatal("failed reservation must not change stock")
	}
}

func TestReserveSumsDuplicateLines(t *testing.T) {
	l := NewLedger()
	_, _ = l.Restock("A", 3)
	if err := l.Reserve("o1", []Line{{"A", 2}, {"a", 2}}); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("err = %v, want ErrInsufficient", err)
	}
}

func TestReleaseReturnsStockAndIsNotRepeatable(t *testing.T) {
	l := NewLedger()
	_, _ = l.Restock("A", 3)
	if err := l.Reserve("o1", []Line{{"A", 3}}); err != nil {
		t.Fatal(err)
	}
	if err := l.Reserve("o1", []Line{{"A", 1}}); !errors.Is(err, ErrAlreadyReserved) {
		t.Fatalf("err = %v", err)
	}
	if err := l.Release("o1"); err != nil {
		t.Fatal(err)
	}
	if l.Available("A") != 3 {
		t.Fatalf("available = %d, want 3", l.Available("A"))
	}
	if err := l.Release("o1"); !errors.Is(err, ErrNoReservation) {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrentReservationsNeverOversell(t *testing.T) {
	l := NewLedger()
	_, _ = l.Restock("A", 10)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if l.Reserve(fmt.Sprint("o", i), []Line{{"A", 1}}) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 10 || l.Available("A") != 0 {
		t.Fatalf("succeeded = %d, left = %d; want 10 and 0", ok, l.Available("A"))
	}
}
