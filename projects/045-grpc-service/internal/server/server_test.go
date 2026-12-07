package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sort"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	inventoryv1 "github.com/abubakaromar18/software-engineering/projects/045-grpc-service/gen/inventory/v1"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/config"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/interceptor"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/inventory"
)

const testToken = "test-token"

// harness runs the real server over an in-memory bufconn listener: the full
// HTTP/2 + interceptor stack, without opening a TCP port.
type harness struct {
	conn   *grpc.ClientConn
	client inventoryv1.InventoryServiceClient
	store  *inventory.Store
}

func newHarness(t *testing.T, token string) *harness {
	t.Helper()
	cfg := config.Defaults
	cfg.Tokens = []string{testToken}
	cfg.WatchBuffer = 32

	store := inventory.NewStore(nil)
	srv, _ := New(cfg, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	unary, stream := interceptor.ClientMetadata(token)
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(unary),
		grpc.WithStreamInterceptor(stream),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &harness{conn: conn, client: inventoryv1.NewInventoryServiceClient(conn), store: store}
}

func ctxWithTimeout(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func TestUnaryCreateAndGet(t *testing.T) {
	h := newHarness(t, testToken)
	ctx := ctxWithTimeout(t, 5*time.Second)

	created, err := h.client.CreateItem(ctx, &inventoryv1.CreateItemRequest{Sku: "W-1", Name: "Widget", InitialQuantity: 10})
	if err != nil {
		t.Fatal(err)
	}
	if created.GetQuantity() != 10 || created.GetUpdatedAt() == nil {
		t.Fatalf("created = %v", created)
	}

	var header metadata.MD
	got, err := h.client.GetItem(ctx, &inventoryv1.GetItemRequest{Sku: "W-1"}, grpc.Header(&header))
	if err != nil {
		t.Fatal(err)
	}
	if got.GetName() != "Widget" {
		t.Fatalf("got %v", got)
	}
	if ids := header.Get(interceptor.RequestIDKey); len(ids) != 1 || ids[0] == "" {
		t.Fatalf("response header should echo a request id, got %v", header)
	}
}

func TestStatusCodes(t *testing.T) {
	h := newHarness(t, testToken)
	ctx := ctxWithTimeout(t, 5*time.Second)
	if _, err := h.client.CreateItem(ctx, &inventoryv1.CreateItemRequest{Sku: "W-1", Name: "Widget"}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		call func() error
		want codes.Code
	}{
		{"not found", func() error {
			_, err := h.client.GetItem(ctx, &inventoryv1.GetItemRequest{Sku: "NOPE"})
			return err
		}, codes.NotFound},
		{"already exists", func() error {
			_, err := h.client.CreateItem(ctx, &inventoryv1.CreateItemRequest{Sku: "W-1", Name: "Again"})
			return err
		}, codes.AlreadyExists},
		{"invalid argument", func() error {
			_, err := h.client.CreateItem(ctx, &inventoryv1.CreateItemRequest{Sku: "bad sku", Name: "x"})
			return err
		}, codes.InvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := status.Code(tc.call()); got != tc.want {
				t.Fatalf("code = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestAuthRequiredExceptHealth(t *testing.T) {
	for _, token := range []string{"", "wrong"} {
		h := newHarness(t, token)
		ctx := ctxWithTimeout(t, 5*time.Second)

		_, err := h.client.GetItem(ctx, &inventoryv1.GetItemRequest{Sku: "W-1"})
		if status.Code(err) != codes.Unauthenticated {
			t.Fatalf("token %q unary: got %v", token, err)
		}
		stream, err := h.client.ListItems(ctx, &inventoryv1.ListItemsRequest{})
		if err == nil {
			_, err = stream.Recv()
		}
		if status.Code(err) != codes.Unauthenticated {
			t.Fatalf("token %q stream: got %v", token, err)
		}

		resp, err := healthpb.NewHealthClient(h.conn).Check(ctx, &healthpb.HealthCheckRequest{Service: "inventory.v1.InventoryService"})
		if err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("health check without token: %v %v", resp, err)
		}
	}
}

func TestExpiredDeadlineIsDeadlineExceeded(t *testing.T) {
	h := newHarness(t, testToken)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := h.client.GetItem(ctx, &inventoryv1.GetItemRequest{Sku: "W-1"})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("got %v", err)
	}
}

func TestListItemsStreamsInOrder(t *testing.T) {
	h := newHarness(t, testToken)
	for _, sku := range []string{"C-1", "A-1", "B-1"} {
		if _, err := h.store.Create(sku, "item", 1); err != nil {
			t.Fatal(err)
		}
	}
	stream, err := h.client.ListItems(ctxWithTimeout(t, 5*time.Second), &inventoryv1.ListItemsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var skus []string
	for {
		item, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		skus = append(skus, item.GetSku())
	}
	if !sort.StringsAreSorted(skus) || len(skus) != 3 {
		t.Fatalf("skus = %v", skus)
	}
}

func TestWatchStockDeliversEventsUntilDeadline(t *testing.T) {
	h := newHarness(t, testToken)
	if _, err := h.store.Create("W-1", "Widget", 1000); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	stream, err := h.client.WatchStock(ctx, &inventoryv1.WatchStockRequest{Skus: []string{"W-1"}})
	if err != nil {
		t.Fatal(err)
	}
	// The watcher registers asynchronously; keep reserving until it reports.
	gotEvent := make(chan *inventoryv1.StockEvent, 1)
	go func() {
		ev, err := stream.Recv()
		if err == nil {
			gotEvent <- ev
		}
	}()
	var ev *inventoryv1.StockEvent
	for ev == nil {
		if _, err := h.store.Reserve("W-1", 1); err != nil {
			t.Fatal(err)
		}
		select {
		case ev = <-gotEvent:
		case <-time.After(20 * time.Millisecond):
		}
	}
	if ev.GetReason() != inventoryv1.StockEventReason_STOCK_EVENT_REASON_RESERVED || ev.GetDelta() != -1 {
		t.Fatalf("event = %v", ev)
	}

	// No more changes: the stream must end with the client's deadline.
	for {
		if _, err := stream.Recv(); err != nil {
			if status.Code(err) != codes.DeadlineExceeded {
				t.Fatalf("stream ended with %v, want DeadlineExceeded", err)
			}
			return
		}
	}
}

func TestBulkAdjustReportsPartialFailures(t *testing.T) {
	h := newHarness(t, testToken)
	if _, err := h.store.Create("W-1", "Widget", 5); err != nil {
		t.Fatal(err)
	}
	stream, err := h.client.BulkAdjust(ctxWithTimeout(t, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []*inventoryv1.AdjustStockRequest{
		{Sku: "W-1", Delta: 10},
		{Sku: "NOPE", Delta: 1},
		{Sku: "W-1", Delta: -100},
		{Sku: "W-1", Delta: -3},
	} {
		if err := stream.Send(req); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := stream.CloseAndRecv()
	if err != nil {
		t.Fatal(err)
	}
	if summary.GetApplied() != 2 || summary.GetRejected() != 2 {
		t.Fatalf("summary = %v", summary)
	}
	if f := summary.GetFailures(); f[0].GetIndex() != 1 || f[1].GetIndex() != 2 {
		t.Fatalf("failure indexes = %v", f)
	}
	if item, _ := h.store.Get("W-1"); item.Quantity != 12 {
		t.Fatalf("quantity = %d, want 12", item.Quantity)
	}
}

func TestReserveBidiStream(t *testing.T) {
	h := newHarness(t, testToken)
	if _, err := h.store.Create("W-1", "Widget", 3); err != nil {
		t.Fatal(err)
	}
	stream, err := h.client.Reserve(ctxWithTimeout(t, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}

	reqs := []*inventoryv1.ReserveRequest{
		{RequestId: "a", Sku: "W-1", Quantity: 2},
		{RequestId: "b", Sku: "W-1", Quantity: 2}, // only 1 left
		{RequestId: "c", Sku: "W-1", Quantity: 1},
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, r := range reqs {
			if err := stream.Send(r); err != nil {
				t.Error(err)
				return
			}
		}
		_ = stream.CloseSend()
	}()

	got := map[string]*inventoryv1.ReserveResponse{}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got[resp.GetRequestId()] = resp
	}
	wg.Wait()

	if !got["a"].GetOk() || got["a"].GetRemaining() != 1 {
		t.Errorf("a = %v", got["a"])
	}
	if got["b"].GetOk() || got["b"].GetReason() == "" || got["b"].GetRemaining() != 1 {
		t.Errorf("b = %v", got["b"])
	}
	if !got["c"].GetOk() || got["c"].GetRemaining() != 0 {
		t.Errorf("c = %v", got["c"])
	}
}
