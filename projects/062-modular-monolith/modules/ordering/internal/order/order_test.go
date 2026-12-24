package order

import (
	"errors"
	"testing"
	"time"
)

func TestPlaceComputesTotalAndValidates(t *testing.T) {
	now := time.Unix(0, 0)
	o, err := Place("o1", "ada", []Line{{"A", 2, 150}, {"B", 1, 1000}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if o.TotalCents != 1300 || o.Status != StatusPlaced {
		t.Fatalf("order = %+v", o)
	}
	if _, err := Place("o2", "ada", nil, now); !errors.Is(err, ErrEmpty) {
		t.Fatalf("err = %v", err)
	}
	if _, err := Place("o3", "ada", []Line{{"A", 0, 1}}, now); !errors.Is(err, ErrInvalidQuantity) {
		t.Fatalf("err = %v", err)
	}
}

func TestCancelOnlyOnce(t *testing.T) {
	o, _ := Place("o1", "ada", []Line{{"A", 1, 1}}, time.Now())
	if err := o.Cancel(); err != nil {
		t.Fatal(err)
	}
	if err := o.Cancel(); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("err = %v", err)
	}
}

func TestRepositoryReturnsCopies(t *testing.T) {
	r := NewRepository()
	o, _ := Place("o1", "ada", []Line{{"A", 1, 1}}, time.Now())
	r.Save(o)
	got, _ := r.Get("o1")
	got.Lines[0].Qty = 99
	_ = got.Cancel()
	again, _ := r.Get("o1")
	if again.Lines[0].Qty != 1 || again.Status != StatusPlaced {
		t.Fatal("mutating a loaded order must not change the store until Save")
	}
}
