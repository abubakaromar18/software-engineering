package eventbus

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type pinged struct{ N int }

func (pinged) EventName() string { return "test.pinged" }

type other struct{}

func (other) EventName() string { return "test.other" }

func TestPublishDeliversInOrderToMatchingSubscribers(t *testing.T) {
	bus := New(nil)
	var got []string
	Subscribe(bus, func(_ context.Context, e pinged) error { got = append(got, "a"); return nil })
	Subscribe(bus, func(_ context.Context, e pinged) error { got = append(got, "b"); return nil })
	Subscribe(bus, func(_ context.Context, e other) error { got = append(got, "other"); return nil })

	bus.Publish(context.Background(), pinged{N: 1})

	if strings.Join(got, ",") != "a,b" {
		t.Fatalf("delivery = %v, want [a b]", got)
	}
}

func TestSubscriberFailuresAreIsolated(t *testing.T) {
	var errs []error
	bus := New(func(_ Event, err error) { errs = append(errs, err) })
	delivered := false
	Subscribe(bus, func(context.Context, pinged) error { return errors.New("boom") })
	Subscribe(bus, func(context.Context, pinged) error { panic("kaboom") })
	Subscribe(bus, func(context.Context, pinged) error { delivered = true; return nil })

	bus.Publish(context.Background(), pinged{})

	if !delivered {
		t.Fatal("later subscriber should still receive the event")
	}
	if len(errs) != 2 || !strings.Contains(errs[1].Error(), "panicked") {
		t.Fatalf("errors = %v, want boom and a recovered panic", errs)
	}
}

func TestPublishWithNoSubscribersIsANoop(t *testing.T) {
	New(nil).Publish(context.Background(), other{})
}
