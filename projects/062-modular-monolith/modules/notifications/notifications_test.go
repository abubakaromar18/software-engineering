package notifications

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/eventbus"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/ordering"
)

func TestReactsToOrderingEvents(t *testing.T) {
	bus := eventbus.New(nil)
	sender := &MemorySender{}
	m := New(bus, sender, nil)
	ctx := context.Background()

	o := ordering.Order{ID: "ord-7", Customer: "ada", TotalCents: 2350, Lines: []ordering.Line{{SKU: "PEN"}}}
	bus.Publish(ctx, ordering.OrderPlaced{Order: o})
	bus.Publish(ctx, ordering.OrderCancelled{Order: o})

	if len(sender.Sent) != 2 {
		t.Fatalf("sent = %v", sender.Sent)
	}
	if !strings.Contains(sender.Sent[0].Body, "$23.50") {
		t.Fatalf("body = %q", sender.Sent[0].Body)
	}
	ns := m.Notifications(ctx)
	if ns[1].Subject != "Order ord-7 cancelled" || ns[1].Seq != 2 {
		t.Fatalf("notifications = %+v", ns)
	}
}

func TestFailedSendIsRecordedAndReportedToBus(t *testing.T) {
	var busErr error
	bus := eventbus.New(func(_ eventbus.Event, err error) { busErr = err })
	m := New(bus, &MemorySender{Fail: true}, nil)

	bus.Publish(context.Background(), ordering.OrderPlaced{Order: ordering.Order{ID: "ord-1", Customer: "bob"}})

	if !errors.Is(busErr, ErrSendFailed) {
		t.Fatalf("bus error = %v", busErr)
	}
	ns := m.Notifications(context.Background())
	if len(ns) != 1 || ns[0].Status != "failed" || ns[0].Error == "" {
		t.Fatalf("notifications = %+v", ns)
	}
}
