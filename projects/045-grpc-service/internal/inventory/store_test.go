package inventory

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var fixedTime = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func newTestStore() *Store { return NewStore(func() time.Time { return fixedTime }) }

func TestCreateValidates(t *testing.T) {
	cases := []struct {
		name, sku, itemName string
		qty                 int64
	}{
		{"empty sku", "", "Widget", 1},
		{"lowercase sku", "abc", "Widget", 1},
		{"sku too long", "A" + string(make([]byte, 64)), "Widget", 1},
		{"empty name", "W-1", "", 1},
		{"negative quantity", "W-1", "Widget", -1},
	}
	s := newTestStore()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Create(tc.sku, tc.itemName, tc.qty)
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("got %v, want ErrInvalidArgument", err)
			}
		})
	}
}

func TestCreateGetAndDuplicate(t *testing.T) {
	s := newTestStore()
	created, err := s.Create("W-1", "Widget", 10)
	if err != nil {
		t.Fatal(err)
	}
	want := Item{SKU: "W-1", Name: "Widget", Quantity: 10, UpdatedAt: fixedTime}
	if created != want {
		t.Fatalf("created = %+v, want %+v", created, want)
	}
	got, err := s.Get("W-1")
	if err != nil || got != want {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := s.Create("W-1", "Other", 1); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("duplicate create: got %v", err)
	}
	if _, err := s.Get("NOPE"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing get: got %v", err)
	}
}

func TestListIsSortedSnapshot(t *testing.T) {
	s := newTestStore()
	for _, sku := range []string{"C", "A", "B"} {
		if _, err := s.Create(sku, "x", 1); err != nil {
			t.Fatal(err)
		}
	}
	items := s.List()
	var skus []string
	for _, it := range items {
		skus = append(skus, it.SKU)
	}
	if fmt.Sprint(skus) != "[A B C]" {
		t.Fatalf("order = %v", skus)
	}
}

func TestAdjustAndReserve(t *testing.T) {
	s := newTestStore()
	mustCreate(t, s, "W-1", 5)

	if item, err := s.Adjust("W-1", 3); err != nil || item.Quantity != 8 {
		t.Fatalf("adjust +3 = %+v, %v", item, err)
	}
	if _, err := s.Adjust("W-1", 0); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("zero delta: %v", err)
	}
	if _, err := s.Adjust("W-1", -9); !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("over write-off: %v", err)
	}
	if _, err := s.Adjust("NOPE", 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing sku: %v", err)
	}

	item, err := s.Reserve("W-1", 8)
	if err != nil || item.Quantity != 0 {
		t.Fatalf("reserve all = %+v, %v", item, err)
	}
	item, err = s.Reserve("W-1", 1)
	if !errors.Is(err, ErrInsufficientStock) || item.Quantity != 0 {
		t.Fatalf("reserve from empty = %+v, %v (want current stock with error)", item, err)
	}
	if _, err := s.Reserve("W-1", 0); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("zero reservation: %v", err)
	}
}

// Many goroutines race to reserve the same stock; exactly the available
// amount must succeed. Run with -race to also check for data races.
func TestConcurrentReservationsNeverOversell(t *testing.T) {
	s := newTestStore()
	mustCreate(t, s, "HOT", 100)

	var ok atomic.Int64
	var wg sync.WaitGroup
	for range 500 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Reserve("HOT", 1); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()

	if ok.Load() != 100 {
		t.Fatalf("%d reservations succeeded, want 100", ok.Load())
	}
	if item, _ := s.Get("HOT"); item.Quantity != 0 {
		t.Fatalf("quantity = %d, want 0", item.Quantity)
	}
}

func TestSubscribeReceivesFilteredEvents(t *testing.T) {
	s := newTestStore()
	all := s.Subscribe(10)
	onlyB := s.Subscribe(10, "B")
	defer all.Close()
	defer onlyB.Close()

	mustCreate(t, s, "A", 1)
	mustCreate(t, s, "B", 2)
	if _, err := s.Reserve("B", 1); err != nil {
		t.Fatal(err)
	}

	got := drain(all, 3)
	if got[0].SKU != "A" || got[1].SKU != "B" || got[2].Reason != ReasonReserved || got[2].Delta != -1 || got[2].Quantity != 1 {
		t.Fatalf("all subscriber got %+v", got)
	}
	gotB := drain(onlyB, 2)
	if gotB[0].Reason != ReasonCreated || gotB[1].Reason != ReasonReserved {
		t.Fatalf("filtered subscriber got %+v", gotB)
	}
	select {
	case ev := <-onlyB.Events():
		t.Fatalf("unexpected extra event %+v", ev)
	default:
	}
}

func TestSlowSubscriberIsDroppedNotBlocking(t *testing.T) {
	s := newTestStore()
	slow := s.Subscribe(2)
	fast := s.Subscribe(100)
	defer fast.Close()

	// Nobody reads from slow; the third event overflows its buffer.
	for i := range 5 {
		mustCreate(t, s, fmt.Sprintf("S-%d", i), 1)
	}

	if n := len(drain(slow, 10)); n != 2 {
		t.Fatalf("slow subscriber got %d buffered events, want 2", n)
	}
	if !slow.Lagged() {
		t.Fatal("slow subscriber should be marked as lagged")
	}
	if n := len(drain(fast, 5)); n != 5 {
		t.Fatalf("fast subscriber got %d events, want 5", n)
	}
	if fast.Lagged() {
		t.Fatal("fast subscriber should not be lagged")
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	s := newTestStore()
	sub := s.Subscribe(1)
	sub.Close()
	sub.Close()
	if _, open := <-sub.Events(); open {
		t.Fatal("channel should be closed")
	}
	mustCreate(t, s, "A", 1) // publishing after close must not panic
}

func mustCreate(t *testing.T, s *Store, sku string, qty int64) {
	t.Helper()
	if _, err := s.Create(sku, "item "+sku, qty); err != nil {
		t.Fatal(err)
	}
}

// drain reads up to max events without blocking past what is buffered.
func drain(sub *Subscription, max int) []Event {
	var out []Event
	for len(out) < max {
		select {
		case ev, open := <-sub.Events():
			if !open {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
	return out
}
