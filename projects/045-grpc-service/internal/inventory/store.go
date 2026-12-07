// Package inventory is the domain layer: stock levels and change events.
// It knows nothing about gRPC; the service package translates between the two.
package inventory

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"
)

// Domain errors. Callers match them with errors.Is; the transport layer maps
// each one to a gRPC status code.
var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrNotFound          = errors.New("item not found")
	ErrAlreadyExists     = errors.New("item already exists")
	ErrInsufficientStock = errors.New("insufficient stock")
)

var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,63}$`)

// Item is one stock-keeping unit and how many units are on hand.
type Item struct {
	SKU       string
	Name      string
	Quantity  int64
	UpdatedAt time.Time
}

// Reason says why stock changed.
type Reason int

const (
	ReasonCreated Reason = iota + 1
	ReasonAdjusted
	ReasonReserved
)

// Event records one change to an item's quantity.
type Event struct {
	SKU      string
	Delta    int64
	Quantity int64 // quantity after the change
	Reason   Reason
	At       time.Time
}

// Store is an in-memory, concurrency-safe inventory with change notifications.
type Store struct {
	mu     sync.RWMutex
	items  map[string]Item
	now    func() time.Time
	subs   map[uint64]*Subscription
	nextID uint64
}

// NewStore returns an empty store. now is injectable so tests can control time;
// pass nil to use time.Now.
func NewStore(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{items: make(map[string]Item), now: now, subs: make(map[uint64]*Subscription)}
}

// Create registers a new SKU with an initial quantity.
func (s *Store) Create(sku, name string, quantity int64) (Item, error) {
	if err := validateSKU(sku); err != nil {
		return Item{}, err
	}
	if name == "" {
		return Item{}, fmt.Errorf("%w: name is required", ErrInvalidArgument)
	}
	if quantity < 0 {
		return Item{}, fmt.Errorf("%w: initial quantity must not be negative", ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[sku]; ok {
		return Item{}, fmt.Errorf("%w: %s", ErrAlreadyExists, sku)
	}
	item := Item{SKU: sku, Name: name, Quantity: quantity, UpdatedAt: s.now()}
	s.items[sku] = item
	s.publishLocked(Event{SKU: sku, Delta: quantity, Quantity: quantity, Reason: ReasonCreated, At: item.UpdatedAt})
	return item, nil
}

// Get returns one item.
func (s *Store) Get(sku string) (Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[sku]
	if !ok {
		return Item{}, fmt.Errorf("%w: %s", ErrNotFound, sku)
	}
	return item, nil
}

// List returns a snapshot of every item, ordered by SKU.
func (s *Store) List() []Item {
	s.mu.RLock()
	out := make([]Item, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, item)
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].SKU < out[j].SKU })
	return out
}

// Adjust adds delta (which may be negative) to an item's quantity. Stock never
// goes below zero.
func (s *Store) Adjust(sku string, delta int64) (Item, error) {
	if delta == 0 {
		return Item{}, fmt.Errorf("%w: delta must not be zero", ErrInvalidArgument)
	}
	return s.change(sku, delta, ReasonAdjusted)
}

// Reserve takes quantity units out of stock for an order.
func (s *Store) Reserve(sku string, quantity int64) (Item, error) {
	if quantity <= 0 {
		return Item{}, fmt.Errorf("%w: quantity must be positive", ErrInvalidArgument)
	}
	return s.change(sku, -quantity, ReasonReserved)
}

func (s *Store) change(sku string, delta int64, reason Reason) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[sku]
	if !ok {
		return Item{}, fmt.Errorf("%w: %s", ErrNotFound, sku)
	}
	if item.Quantity+delta < 0 {
		return item, fmt.Errorf("%w: %s has %d, needs %d", ErrInsufficientStock, sku, item.Quantity, -delta)
	}
	item.Quantity += delta
	item.UpdatedAt = s.now()
	s.items[sku] = item
	s.publishLocked(Event{SKU: sku, Delta: delta, Quantity: item.Quantity, Reason: reason, At: item.UpdatedAt})
	return item, nil
}

func validateSKU(sku string) error {
	if !skuPattern.MatchString(sku) {
		return fmt.Errorf("%w: sku %q must be 1-64 chars of A-Z, 0-9 and '-'", ErrInvalidArgument, sku)
	}
	return nil
}
