// Package eventbus is the in-process publish/subscribe channel modules use to
// talk to each other without compile-time coupling in the "wrong" direction.
//
// A publisher never knows who is listening. Delivery is synchronous and
// in-order, which keeps the monolith deterministic and easy to test; a
// subscriber failure is reported to the configured error handler but never
// fails the publisher, because side effects (e-mails, projections) must not
// roll back the business transaction that emitted the event.
package eventbus

import (
	"context"
	"fmt"
	"sync"
)

// Event is anything with a stable, globally unique name such as
// "ordering.order_placed". Names are namespaced by the owning module.
type Event interface {
	EventName() string
}

// Publisher is the narrow interface handed to modules that emit events.
type Publisher interface {
	Publish(ctx context.Context, e Event)
}

// ErrorHandler receives subscriber failures (including recovered panics).
type ErrorHandler func(event Event, err error)

type handler func(ctx context.Context, e Event) error

// Bus is a concurrency-safe, synchronous event bus.
type Bus struct {
	mu       sync.RWMutex
	handlers map[string][]handler
	onError  ErrorHandler
}

// New returns a bus. A nil onError discards subscriber errors.
func New(onError ErrorHandler) *Bus {
	if onError == nil {
		onError = func(Event, error) {}
	}
	return &Bus{handlers: make(map[string][]handler), onError: onError}
}

// Publish delivers e to every subscriber of e.EventName(), in subscription order.
func (b *Bus) Publish(ctx context.Context, e Event) {
	b.mu.RLock()
	hs := append([]handler(nil), b.handlers[e.EventName()]...)
	b.mu.RUnlock()

	for _, h := range hs {
		if err := safeCall(ctx, h, e); err != nil {
			b.onError(e, err)
		}
	}
}

// Subscribe registers a typed handler. The event name is taken from the zero
// value of T, so subscribers cannot misspell topic strings.
func Subscribe[T Event](b *Bus, fn func(ctx context.Context, e T) error) {
	var zero T
	name := zero.EventName()

	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers[name] = append(b.handlers[name], func(ctx context.Context, e Event) error {
		typed, ok := e.(T)
		if !ok {
			return fmt.Errorf("eventbus: %q delivered as %T, subscriber expects %T", name, e, zero)
		}
		return fn(ctx, typed)
	})
}

func safeCall(ctx context.Context, h handler, e Event) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("eventbus: subscriber panicked: %v", r)
		}
	}()
	return h(ctx, e)
}
