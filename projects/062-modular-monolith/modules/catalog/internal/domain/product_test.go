package domain

import (
	"errors"
	"testing"
)

func TestNewProductValidates(t *testing.T) {
	cases := []struct {
		name  string
		sku   string
		title string
		price int64
		ok    bool
	}{
		{"valid and normalised", " book-1 ", "Go in Action", 3999, true},
		{"bad sku", "x", "Name", 100, false},
		{"empty name", "BOOK-1", "  ", 100, false},
		{"zero price", "BOOK-1", "Name", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewProduct(tc.sku, tc.title, tc.price)
			if tc.ok {
				if err != nil || p.SKU != "BOOK-1" {
					t.Fatalf("got %+v, %v", p, err)
				}
				return
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestRepositoryRejectsDuplicatesAndListsSorted(t *testing.T) {
	r := NewRepository()
	b, _ := NewProduct("B-2", "Bee", 1)
	a, _ := NewProduct("A-1", "Ay", 1)
	_ = r.Add(b)
	_ = r.Add(a)
	if err := r.Add(a); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("err = %v, want ErrDuplicate", err)
	}
	if got := r.List(); got[0].SKU != "A-1" || got[1].SKU != "B-2" {
		t.Fatalf("List() = %v", got)
	}
	if _, err := r.Get("a-1"); err != nil {
		t.Fatalf("Get is case-insensitive: %v", err)
	}
}
