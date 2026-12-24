package ordering

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/eventbus"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/catalog"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/inventory"
)

// Fakes implement only the consumer-defined ports, proving ordering can be
// tested without constructing the real catalog or inventory modules.

type fakeCatalog map[string]int64

func (f fakeCatalog) Product(_ context.Context, sku string) (catalog.Product, error) {
	price, ok := f[sku]
	if !ok {
		return catalog.Product{}, catalog.ErrNotFound
	}
	return catalog.Product{SKU: sku, Name: sku, PriceCents: price}, nil
}

type fakeInventory struct {
	reserveErr error
	reserved   map[string][]inventory.Line
	released   []string
}

func (f *fakeInventory) Reserve(_ context.Context, id string, ls []inventory.Line) error {
	if f.reserveErr != nil {
		return f.reserveErr
	}
	f.reserved[id] = ls
	return nil
}

func (f *fakeInventory) Release(_ context.Context, id string) error {
	f.released = append(f.released, id)
	return nil
}

type recorder struct{ events []eventbus.Event }

func (r *recorder) Publish(_ context.Context, e eventbus.Event) { r.events = append(r.events, e) }

func newModule(t *testing.T, inv *fakeInventory, rec *recorder) *Module {
	t.Helper()
	m, err := New(Deps{
		Catalog:   fakeCatalog{"PEN": 150, "BOOK": 2000},
		Inventory: inv,
		Events:    rec,
		Now:       func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		NewID:     func() string { return "ord-1" },
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPlaceOrderPricesReservesAndPublishes(t *testing.T) {
	inv := &fakeInventory{reserved: map[string][]inventory.Line{}}
	rec := &recorder{}
	m := newModule(t, inv, rec)

	o, err := m.PlaceOrder(context.Background(), PlaceRequest{
		Customer: "ada",
		Lines:    []LineRequest{{"PEN", 2}, {"BOOK", 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.TotalCents != 2300 || o.Status != "placed" {
		t.Fatalf("order = %+v", o)
	}
	if len(inv.reserved["ord-1"]) != 2 {
		t.Fatalf("reserved = %v", inv.reserved)
	}
	if len(rec.events) != 1 || rec.events[0].(OrderPlaced).Order.ID != "ord-1" {
		t.Fatalf("events = %v", rec.events)
	}
}

func TestPlaceOrderErrors(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		resErr error
		req    PlaceRequest
		want   error
	}{
		{"no customer", nil, PlaceRequest{Lines: []LineRequest{{"PEN", 1}}}, ErrInvalid},
		{"no lines", nil, PlaceRequest{Customer: "ada"}, ErrInvalid},
		{"unknown sku", nil, PlaceRequest{Customer: "ada", Lines: []LineRequest{{"NOPE", 1}}}, ErrUnknownProduct},
		{"out of stock", inventory.ErrInsufficientStock, PlaceRequest{Customer: "ada", Lines: []LineRequest{{"PEN", 1}}}, ErrOutOfStock},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recorder{}
			m := newModule(t, &fakeInventory{reserveErr: tc.resErr, reserved: map[string][]inventory.Line{}}, rec)
			_, err := m.PlaceOrder(ctx, tc.req)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(rec.events) != 0 || len(m.Orders(ctx)) != 0 {
				t.Fatal("a failed placement must not store an order or publish events")
			}
		})
	}
}

func TestCancelOrderReleasesStockOnce(t *testing.T) {
	ctx := context.Background()
	inv := &fakeInventory{reserved: map[string][]inventory.Line{}}
	rec := &recorder{}
	m := newModule(t, inv, rec)
	if _, err := m.PlaceOrder(ctx, PlaceRequest{Customer: "ada", Lines: []LineRequest{{"PEN", 1}}}); err != nil {
		t.Fatal(err)
	}

	o, err := m.CancelOrder(ctx, "ord-1")
	if err != nil || o.Status != "cancelled" {
		t.Fatalf("cancel = %+v, %v", o, err)
	}
	if _, err := m.CancelOrder(ctx, "ord-1"); !errors.Is(err, ErrConflict) {
		t.Fatalf("second cancel err = %v", err)
	}
	if _, err := m.CancelOrder(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if len(inv.released) != 1 {
		t.Fatalf("released = %v", inv.released)
	}
	if _, ok := rec.events[len(rec.events)-1].(OrderCancelled); !ok {
		t.Fatalf("last event = %T", rec.events[len(rec.events)-1])
	}
}

func TestNewRequiresDependencies(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("expected error for missing dependencies")
	}
}
