// Package catalog is the public face of the catalog module: the only package
// other modules may import. It exposes DTOs, sentinel errors and the Module
// type; the model and storage live under catalog/internal.
package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/catalog/internal/domain"
)

// Public errors. Callers match with errors.Is; internal errors are translated
// so the private domain package never leaks through the API.
var (
	ErrNotFound = errors.New("catalog: product not found")
	ErrConflict = errors.New("catalog: product already exists")
	ErrInvalid  = errors.New("catalog: invalid product")
)

// Product is the published contract other modules depend on.
type Product struct {
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
}

// Module owns the catalog's state and behaviour.
type Module struct {
	repo *domain.Repository
}

func New() *Module {
	return &Module{repo: domain.NewRepository()}
}

// AddProduct creates a product.
func (m *Module) AddProduct(_ context.Context, p Product) (Product, error) {
	dp, err := domain.NewProduct(p.SKU, p.Name, p.PriceCents)
	if err != nil {
		return Product{}, translate(err)
	}
	if err := m.repo.Add(dp); err != nil {
		return Product{}, translate(err)
	}
	return toDTO(dp), nil
}

// Product looks a product up by SKU (case-insensitive).
func (m *Module) Product(_ context.Context, sku string) (Product, error) {
	dp, err := m.repo.Get(sku)
	if err != nil {
		return Product{}, translate(err)
	}
	return toDTO(dp), nil
}

// Products lists every product ordered by SKU.
func (m *Module) Products(_ context.Context) []Product {
	ps := m.repo.List()
	out := make([]Product, len(ps))
	for i, p := range ps {
		out[i] = toDTO(p)
	}
	return out
}

func toDTO(p domain.Product) Product {
	return Product{SKU: p.SKU, Name: p.Name, PriceCents: p.PriceCents}
}

// translate maps private domain errors onto the public error contract while
// keeping the original message for humans.
func translate(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, domain.ErrDuplicate):
		return fmt.Errorf("%w: %w", ErrConflict, err)
	case errors.Is(err, domain.ErrInvalid):
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	default:
		return err
	}
}
