// Package ordering is the public API of the ordering module. It coordinates
// the catalog (prices) and inventory (reservations) through small,
// consumer-defined ports, and announces outcomes as events.
package ordering

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/eventbus"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/catalog"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/inventory"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/ordering/internal/order"
)

var (
	ErrNotFound       = errors.New("ordering: order not found")
	ErrInvalid        = errors.New("ordering: invalid order")
	ErrUnknownProduct = errors.New("ordering: unknown product")
	ErrOutOfStock     = errors.New("ordering: out of stock")
	ErrConflict       = errors.New("ordering: order cannot change state")
)

// ProductLookup is the slice of the catalog module that ordering needs.
// Declaring it here (consumer side) keeps ordering testable with tiny fakes
// and documents exactly which capabilities cross the boundary.
type ProductLookup interface {
	Product(ctx context.Context, sku string) (catalog.Product, error)
}

// StockReserver is the slice of the inventory module that ordering needs.
type StockReserver interface {
	Reserve(ctx context.Context, orderID string, lines []inventory.Line) error
	Release(ctx context.Context, orderID string) error
}

// Deps are the collaborators injected by the composition root.
type Deps struct {
	Catalog   ProductLookup
	Inventory StockReserver
	Events    eventbus.Publisher
	Now       func() time.Time // optional; defaults to time.Now
	NewID     func() string    // optional; defaults to ord-000001, ord-000002, ...
}

// LineRequest is one requested SKU and quantity.
type LineRequest struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

// PlaceRequest is the input to PlaceOrder.
type PlaceRequest struct {
	Customer string        `json:"customer"`
	Lines    []LineRequest `json:"lines"`
}

// Line and Order are the published read models.
type Line struct {
	SKU            string `json:"sku"`
	Qty            int    `json:"qty"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

type Order struct {
	ID         string    `json:"id"`
	Customer   string    `json:"customer"`
	Status     string    `json:"status"`
	Lines      []Line    `json:"lines"`
	TotalCents int64     `json:"total_cents"`
	PlacedAt   time.Time `json:"placed_at"`
}

type Module struct {
	deps Deps
	repo *order.Repository
}

// New validates dependencies and returns the module.
func New(d Deps) (*Module, error) {
	if d.Catalog == nil || d.Inventory == nil || d.Events == nil {
		return nil, errors.New("ordering: Catalog, Inventory and Events are required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.NewID == nil {
		var seq atomic.Uint64
		d.NewID = func() string { return fmt.Sprintf("ord-%06d", seq.Add(1)) }
	}
	return &Module{deps: d, repo: order.NewRepository()}, nil
}

// PlaceOrder prices the lines from the catalog, reserves stock, stores the
// order and publishes OrderPlaced. Stock is reserved before the order is
// persisted, so a stored order always has its stock held.
func (m *Module) PlaceOrder(ctx context.Context, req PlaceRequest) (Order, error) {
	if req.Customer == "" {
		return Order{}, fmt.Errorf("%w: customer is required", ErrInvalid)
	}
	lines := make([]order.Line, 0, len(req.Lines))
	for _, lr := range req.Lines {
		p, err := m.deps.Catalog.Product(ctx, lr.SKU)
		if errors.Is(err, catalog.ErrNotFound) {
			return Order{}, fmt.Errorf("%w: %s", ErrUnknownProduct, lr.SKU)
		} else if err != nil {
			return Order{}, fmt.Errorf("ordering: catalog lookup: %w", err)
		}
		lines = append(lines, order.Line{SKU: p.SKU, Qty: lr.Qty, UnitPriceCents: p.PriceCents})
	}

	o, err := order.Place(m.deps.NewID(), req.Customer, lines, m.deps.Now().UTC())
	if err != nil {
		return Order{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if err := m.deps.Inventory.Reserve(ctx, o.ID, toInventoryLines(o.Lines)); err != nil {
		if errors.Is(err, inventory.ErrInsufficientStock) {
			return Order{}, fmt.Errorf("%w: %w", ErrOutOfStock, err)
		}
		return Order{}, fmt.Errorf("ordering: reserve stock: %w", err)
	}
	m.repo.Save(o)

	dto := toDTO(o)
	m.deps.Events.Publish(ctx, OrderPlaced{Order: dto})
	return dto, nil
}

// CancelOrder releases the reservation and publishes OrderCancelled.
func (m *Module) CancelOrder(ctx context.Context, id string) (Order, error) {
	o, err := m.repo.Get(id)
	if err != nil {
		return Order{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	if err := o.Cancel(); err != nil {
		return Order{}, fmt.Errorf("%w: %w", ErrConflict, err)
	}
	if err := m.deps.Inventory.Release(ctx, o.ID); err != nil {
		return Order{}, fmt.Errorf("ordering: release stock: %w", err)
	}
	m.repo.Save(o)

	dto := toDTO(o)
	m.deps.Events.Publish(ctx, OrderCancelled{Order: dto})
	return dto, nil
}

func (m *Module) Order(_ context.Context, id string) (Order, error) {
	o, err := m.repo.Get(id)
	if err != nil {
		return Order{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return toDTO(o), nil
}

func (m *Module) Orders(_ context.Context) []Order {
	os := m.repo.List()
	out := make([]Order, len(os))
	for i := range os {
		out[i] = toDTO(&os[i])
	}
	return out
}

func toInventoryLines(ls []order.Line) []inventory.Line {
	out := make([]inventory.Line, len(ls))
	for i, l := range ls {
		out[i] = inventory.Line{SKU: l.SKU, Qty: l.Qty}
	}
	return out
}

func toDTO(o *order.Order) Order {
	lines := make([]Line, len(o.Lines))
	for i, l := range o.Lines {
		lines[i] = Line{SKU: l.SKU, Qty: l.Qty, UnitPriceCents: l.UnitPriceCents}
	}
	return Order{
		ID: o.ID, Customer: o.Customer, Status: string(o.Status),
		Lines: lines, TotalCents: o.TotalCents, PlacedAt: o.PlacedAt,
	}
}
