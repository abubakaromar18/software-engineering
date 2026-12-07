package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/abubakaromar18/software-engineering/projects/045-grpc-service/gen/inventory/v1"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/inventory"
)

func TestToStatus(t *testing.T) {
	cases := map[error]codes.Code{
		fmt.Errorf("%w: x", inventory.ErrInvalidArgument):   codes.InvalidArgument,
		fmt.Errorf("%w: x", inventory.ErrNotFound):          codes.NotFound,
		fmt.Errorf("%w: x", inventory.ErrAlreadyExists):     codes.AlreadyExists,
		fmt.Errorf("%w: x", inventory.ErrInsufficientStock): codes.FailedPrecondition,
		errors.New("disk on fire"):                          codes.Internal,
	}
	for err, want := range cases {
		got := toStatus(err)
		if status.Code(got) != want {
			t.Errorf("%v -> %s, want %s", err, status.Code(got), want)
		}
	}
	if msg := status.Convert(toStatus(errors.New("disk on fire"))).Message(); msg != "internal error" {
		t.Errorf("internal error text leaked: %q", msg)
	}
}

// blockingStream stands in for a client whose network connection has stalled:
// Send blocks until the test releases it.
type blockingStream struct {
	grpc.ServerStream
	ctx     context.Context
	sending chan struct{}
	release chan struct{}
	sent    int
}

func (b *blockingStream) Context() context.Context { return b.ctx }
func (b *blockingStream) Send(*inventoryv1.StockEvent) error {
	if b.sent == 0 {
		close(b.sending)
		<-b.release
	}
	b.sent++
	return nil
}

func TestWatchStockDropsStalledWatcher(t *testing.T) {
	store := inventory.NewStore(nil)
	svc := New(store, 1)
	stream := &blockingStream{ctx: context.Background(), sending: make(chan struct{}), release: make(chan struct{})}

	done := make(chan error, 1)
	go func() { done <- svc.WatchStock(&inventoryv1.WatchStockRequest{}, stream) }()

	// Create items until the watcher is subscribed and stuck in Send.
	for i := 0; ; i++ {
		if _, err := store.Create(fmt.Sprintf("W-%d", i), "w", 1); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stream.sending:
		case <-time.After(10 * time.Millisecond):
			continue
		}
		break
	}
	// One event fills the 1-slot buffer, the next overflows it.
	for _, sku := range []string{"OVER-1", "OVER-2"} {
		if _, err := store.Create(sku, "w", 1); err != nil {
			t.Fatal(err)
		}
	}
	close(stream.release)

	select {
	case err := <-done:
		if status.Code(err) != codes.ResourceExhausted {
			t.Fatalf("got %v, want ResourceExhausted", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WatchStock did not return")
	}
	if stream.sent != 2 {
		t.Fatalf("sent %d events before being dropped, want 2 (stuck one + buffered one)", stream.sent)
	}
}
