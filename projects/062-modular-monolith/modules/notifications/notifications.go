// Package notifications is the public API of the notifications module. It is
// purely reactive: it subscribes to ordering events and has no inbound calls
// from other modules, so ordering does not know it exists.
package notifications

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/eventbus"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/notifications/internal/outbox"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/ordering"
)

// Message is what a Sender delivers.
type Message struct {
	Recipient string
	Subject   string
	Body      string
}

// Sender is the outbound port to a real provider (SMTP, SMS, push...).
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Notification is the published read model of an outbox entry.
type Notification struct {
	Seq       int       `json:"seq"`
	Recipient string    `json:"recipient"`
	Subject   string    `json:"subject"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	At        time.Time `json:"at"`
}

type Module struct {
	sender Sender
	log    *outbox.Log
	now    func() time.Time
}

// New wires the module to the bus. A nil sender uses the logging sender.
func New(bus *eventbus.Bus, sender Sender, logger *slog.Logger) *Module {
	if sender == nil {
		sender = &LogSender{Logger: logger}
	}
	m := &Module{sender: sender, log: &outbox.Log{}, now: time.Now}
	eventbus.Subscribe(bus, m.onOrderPlaced)
	eventbus.Subscribe(bus, m.onOrderCancelled)
	return m
}

func (m *Module) onOrderPlaced(ctx context.Context, e ordering.OrderPlaced) error {
	return m.notify(ctx, Message{
		Recipient: e.Order.Customer,
		Subject:   fmt.Sprintf("Order %s confirmed", e.Order.ID),
		Body:      fmt.Sprintf("Thanks %s! %d line(s), total %s.", e.Order.Customer, len(e.Order.Lines), money(e.Order.TotalCents)),
	})
}

func (m *Module) onOrderCancelled(ctx context.Context, e ordering.OrderCancelled) error {
	return m.notify(ctx, Message{
		Recipient: e.Order.Customer,
		Subject:   fmt.Sprintf("Order %s cancelled", e.Order.ID),
		Body:      "Your order was cancelled and any reserved stock released.",
	})
}

// notify sends and always records the attempt; the error is returned so the
// bus can report it, but it never propagates back into ordering.
func (m *Module) notify(ctx context.Context, msg Message) error {
	entry := outbox.Entry{Recipient: msg.Recipient, Subject: msg.Subject, Body: msg.Body, Status: outbox.StatusSent, At: m.now().UTC()}
	err := m.sender.Send(ctx, msg)
	if err != nil {
		entry.Status, entry.Error = outbox.StatusFailed, err.Error()
	}
	m.log.Append(entry)
	if err != nil {
		return fmt.Errorf("notifications: send %q: %w", msg.Subject, err)
	}
	return nil
}

// Notifications lists every attempted notification, oldest first.
func (m *Module) Notifications(_ context.Context) []Notification {
	es := m.log.Entries()
	out := make([]Notification, len(es))
	for i, e := range es {
		out[i] = Notification{Seq: e.Seq, Recipient: e.Recipient, Subject: e.Subject, Status: string(e.Status), Error: e.Error, At: e.At}
	}
	return out
}

func money(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

// LogSender is the default Sender: it writes messages to a structured logger
// instead of contacting a real provider.
type LogSender struct {
	Logger *slog.Logger
}

func (s *LogSender) Send(_ context.Context, m Message) error {
	if s.Logger != nil {
		s.Logger.Info("notification sent", "to", m.Recipient, "subject", m.Subject)
	}
	return nil
}

// MemorySender records messages and can be told to fail; useful in tests and demos.
type MemorySender struct {
	mu   sync.Mutex
	Sent []Message
	Fail bool
}

var ErrSendFailed = errors.New("notifications: provider unavailable")

func (s *MemorySender) Send(_ context.Context, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Fail {
		return ErrSendFailed
	}
	s.Sent = append(s.Sent, m)
	return nil
}
