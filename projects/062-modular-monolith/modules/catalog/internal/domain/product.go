// Package domain holds the catalog's private model. Nothing outside the
// catalog module can import it (Go's internal/ rule), so it is free to change
// shape without breaking other modules.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	ErrNotFound  = errors.New("product not found")
	ErrDuplicate = errors.New("product already exists")
	ErrInvalid   = errors.New("invalid product")
)

var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{1,31}$`)

// Product is a sellable item. Prices are integer cents to avoid float drift.
type Product struct {
	SKU        string
	Name       string
	PriceCents int64
}

// NewProduct validates and normalises a product.
func NewProduct(sku, name string, priceCents int64) (Product, error) {
	sku = strings.ToUpper(strings.TrimSpace(sku))
	name = strings.TrimSpace(name)
	switch {
	case !skuPattern.MatchString(sku):
		return Product{}, fmt.Errorf("%w: sku %q must be 2-32 chars of A-Z, 0-9 or '-'", ErrInvalid, sku)
	case name == "":
		return Product{}, fmt.Errorf("%w: name is required", ErrInvalid)
	case priceCents <= 0:
		return Product{}, fmt.Errorf("%w: price must be positive", ErrInvalid)
	}
	return Product{SKU: sku, Name: name, PriceCents: priceCents}, nil
}

// Repository is an in-memory, concurrency-safe product store.
type Repository struct {
	mu       sync.RWMutex
	products map[string]Product
}

func NewRepository() *Repository {
	return &Repository{products: make(map[string]Product)}
}

func (r *Repository) Add(p Product) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.products[p.SKU]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicate, p.SKU)
	}
	r.products[p.SKU] = p
	return nil
}

func (r *Repository) Get(sku string) (Product, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.products[strings.ToUpper(sku)]
	if !ok {
		return Product{}, fmt.Errorf("%w: %s", ErrNotFound, sku)
	}
	return p, nil
}

// List returns all products sorted by SKU for stable output.
func (r *Repository) List() []Product {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Product, 0, len(r.products))
	for _, p := range r.products {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SKU < out[j].SKU })
	return out
}
