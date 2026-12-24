package inventory

import (
	"context"
	"errors"
	"testing"
)

func TestModuleExposesPublicErrors(t *testing.T) {
	ctx := context.Background()
	m := New()
	if _, err := m.Restock(ctx, "PEN", 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("restock 0: err = %v", err)
	}
	if _, err := m.Restock(ctx, "PEN", 2); err != nil {
		t.Fatal(err)
	}
	if err := m.Reserve(ctx, "o1", []Line{{SKU: "PEN", Qty: 3}}); !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("overdraw: err = %v", err)
	}
	if err := m.Reserve(ctx, "o1", []Line{{SKU: "pen", Qty: 2}}); err != nil {
		t.Fatal(err)
	}
	if got := m.Available(ctx, "PEN").Available; got != 0 {
		t.Fatalf("available = %d", got)
	}
	if err := m.Release(ctx, "o2"); !errors.Is(err, ErrConflict) {
		t.Fatalf("release unknown: err = %v", err)
	}
}
