package catalog

import (
	"context"
	"errors"
	"testing"
)

func TestModuleTranslatesDomainErrorsToPublicContract(t *testing.T) {
	ctx := context.Background()
	m := New()
	if _, err := m.AddProduct(ctx, Product{SKU: "pen-1", Name: "Pen", PriceCents: 150}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddProduct(ctx, Product{SKU: "PEN-1", Name: "Pen", PriceCents: 150}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate: err = %v", err)
	}
	if _, err := m.AddProduct(ctx, Product{SKU: "PEN-2", Name: "", PriceCents: 150}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid: err = %v", err)
	}
	if _, err := m.Product(ctx, "NOPE"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
	p, err := m.Product(ctx, "pen-1")
	if err != nil || p.PriceCents != 150 {
		t.Fatalf("Product() = %+v, %v", p, err)
	}
}
