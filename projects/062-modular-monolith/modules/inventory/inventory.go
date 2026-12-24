// Package inventory is the public API of the inventory module. It owns stock
// levels and reservations and depends on no other module.
package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/inventory/internal/stock"
)

var (
	ErrInsufficientStock = errors.New("inventory: insufficient stock")
	ErrConflict          = errors.New("inventory: reservation conflict")
	ErrInvalid           = errors.New("inventory: invalid request")
)

// Line is one SKU/quantity pair to reserve.
type Line struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

// Level reports free stock for a SKU.
type Level struct {
	SKU       string `json:"sku"`
	Available int    `json:"available"`
}

type Module struct {
	ledger *stock.Ledger
}

func New() *Module {
	return &Module{ledger: stock.NewLedger()}
}

func (m *Module) Restock(_ context.Context, sku string, qty int) (Level, error) {
	n, err := m.ledger.Restock(sku, qty)
	if err != nil {
		return Level{}, translate(err)
	}
	return Level{SKU: sku, Available: n}, nil
}

func (m *Module) Available(_ context.Context, sku string) Level {
	return Level{SKU: sku, Available: m.ledger.Available(sku)}
}

// Reserve atomically holds stock for an order.
func (m *Module) Reserve(_ context.Context, orderID string, lines []Line) error {
	sl := make([]stock.Line, len(lines))
	for i, ln := range lines {
		sl[i] = stock.Line{SKU: ln.SKU, Qty: ln.Qty}
	}
	return translate(m.ledger.Reserve(orderID, sl))
}

// Release frees an order's reservation.
func (m *Module) Release(_ context.Context, orderID string) error {
	return translate(m.ledger.Release(orderID))
}

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, stock.ErrInsufficient):
		return fmt.Errorf("%w: %w", ErrInsufficientStock, err)
	case errors.Is(err, stock.ErrAlreadyReserved), errors.Is(err, stock.ErrNoReservation):
		return fmt.Errorf("%w: %w", ErrConflict, err)
	case errors.Is(err, stock.ErrInvalidQuantity):
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	default:
		return err
	}
}
