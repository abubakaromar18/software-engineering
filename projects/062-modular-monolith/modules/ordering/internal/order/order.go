// Package order holds the ordering module's private aggregate and store.
package order

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotFound          = errors.New("order not found")
	ErrEmpty             = errors.New("order has no lines")
	ErrInvalidQuantity   = errors.New("quantity must be positive")
	ErrInvalidTransition = errors.New("invalid status transition")
)

type Status string

const (
	StatusPlaced    Status = "placed"
	StatusCancelled Status = "cancelled"
)

// Line is a priced order line. The unit price is copied from the catalog at
// placement time so later price changes never alter an existing order.
type Line struct {
	SKU            string
	Qty            int
	UnitPriceCents int64
}

// Order is the aggregate root; its invariants are enforced by its methods.
type Order struct {
	ID         string
	Customer   string
	Lines      []Line
	Status     Status
	PlacedAt   time.Time
	TotalCents int64
}

// Place creates a new order in the placed state.
func Place(id, customer string, lines []Line, now time.Time) (*Order, error) {
	if len(lines) == 0 {
		return nil, ErrEmpty
	}
	var total int64
	for _, ln := range lines {
		if ln.Qty <= 0 {
			return nil, fmt.Errorf("%w: %s", ErrInvalidQuantity, ln.SKU)
		}
		total += int64(ln.Qty) * ln.UnitPriceCents
	}
	return &Order{
		ID:         id,
		Customer:   customer,
		Lines:      append([]Line(nil), lines...),
		Status:     StatusPlaced,
		PlacedAt:   now,
		TotalCents: total,
	}, nil
}

// Cancel moves a placed order to cancelled.
func (o *Order) Cancel() error {
	if o.Status != StatusPlaced {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, o.Status, StatusCancelled)
	}
	o.Status = StatusCancelled
	return nil
}

// Repository stores copies of orders so callers cannot mutate stored state.
type Repository struct {
	mu     sync.RWMutex
	orders map[string]Order
}

func NewRepository() *Repository {
	return &Repository{orders: make(map[string]Order)}
}

func (r *Repository) Save(o *Order) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *o
	cp.Lines = append([]Line(nil), o.Lines...)
	r.orders[o.ID] = cp
}

func (r *Repository) Get(id string) (*Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	o, ok := r.orders[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	o.Lines = append([]Line(nil), o.Lines...)
	return &o, nil
}

// List returns orders oldest first.
func (r *Repository) List() []Order {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Order, 0, len(r.orders))
	for _, o := range r.orders {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PlacedAt.Equal(out[j].PlacedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].PlacedAt.Before(out[j].PlacedAt)
	})
	return out
}
