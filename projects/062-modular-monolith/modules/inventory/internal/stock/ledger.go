// Package stock implements the inventory module's private stock ledger.
package stock

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrInsufficient    = errors.New("insufficient stock")
	ErrAlreadyReserved = errors.New("order already has a reservation")
	ErrNoReservation   = errors.New("no reservation for order")
	ErrInvalidQuantity = errors.New("quantity must be positive")
)

// Line is one SKU/quantity pair of a reservation.
type Line struct {
	SKU string
	Qty int
}

// Ledger tracks free stock per SKU and stock held for orders. All mutations
// happen under one lock so multi-line reservations are atomic.
type Ledger struct {
	mu           sync.Mutex
	free         map[string]int
	reservations map[string][]Line
}

func NewLedger() *Ledger {
	return &Ledger{free: make(map[string]int), reservations: make(map[string][]Line)}
}

func norm(sku string) string { return strings.ToUpper(strings.TrimSpace(sku)) }

// Restock adds qty units of sku to free stock and returns the new level.
func (l *Ledger) Restock(sku string, qty int) (int, error) {
	if qty <= 0 {
		return 0, ErrInvalidQuantity
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.free[norm(sku)] += qty
	return l.free[norm(sku)], nil
}

// Available reports free (unreserved) units of sku.
func (l *Ledger) Available(sku string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.free[norm(sku)]
}

// Reserve holds stock for every line or for none of them. Lines for the same
// SKU are summed before checking, so a split order cannot overdraw.
func (l *Ledger) Reserve(orderID string, lines []Line) error {
	need := make(map[string]int, len(lines))
	for _, ln := range lines {
		if ln.Qty <= 0 {
			return fmt.Errorf("%w: %s", ErrInvalidQuantity, ln.SKU)
		}
		need[norm(ln.SKU)] += ln.Qty
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.reservations[orderID]; exists {
		return fmt.Errorf("%w: %s", ErrAlreadyReserved, orderID)
	}
	for sku, qty := range need {
		if l.free[sku] < qty {
			return fmt.Errorf("%w: %s has %d, need %d", ErrInsufficient, sku, l.free[sku], qty)
		}
	}
	held := make([]Line, 0, len(need))
	for sku, qty := range need {
		l.free[sku] -= qty
		held = append(held, Line{SKU: sku, Qty: qty})
	}
	l.reservations[orderID] = held
	return nil
}

// Release returns an order's held stock to the free pool.
func (l *Ledger) Release(orderID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	held, ok := l.reservations[orderID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoReservation, orderID)
	}
	for _, ln := range held {
		l.free[ln.SKU] += ln.Qty
	}
	delete(l.reservations, orderID)
	return nil
}
