// Command client is a small CLI for the inventory service that exercises each
// RPC shape.
//
//	client [flags] create SKU NAME QTY
//	client [flags] get SKU
//	client [flags] list
//	client [flags] watch [SKU...]           (ends at -timeout or Ctrl-C)
//	client [flags] adjust SKU=DELTA...      (client streaming)
//	client [flags] reserve SKU=QTY...       (bidirectional streaming)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/abubakaromar18/software-engineering/projects/045-grpc-service/gen/inventory/v1"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/interceptor"
)

func main() {
	addr := flag.String("addr", "localhost:50051", "server address")
	token := flag.String("token", os.Getenv("INVENTORY_TOKEN"), "bearer token (default $INVENTORY_TOKEN)")
	timeout := flag.Duration("timeout", 5*time.Second, "deadline for the whole call")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: client [flags] create|get|list|watch|adjust|reserve args...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	if err := run(*addr, *token, *timeout, flag.Args()); err != nil {
		if st, ok := status.FromError(err); ok {
			fmt.Fprintf(os.Stderr, "error: %s: %s\n", st.Code(), st.Message())
		} else {
			fmt.Fprintln(os.Stderr, "error:", err)
		}
		os.Exit(1)
	}
}

func run(addr, token string, timeout time.Duration, args []string) error {
	unary, stream := interceptor.ClientMetadata(token)
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()), // localhost demo; use TLS elsewhere
		grpc.WithUnaryInterceptor(unary),
		grpc.WithStreamInterceptor(stream),
	)
	if err != nil {
		return err
	}
	defer conn.Close()
	client := inventoryv1.NewInventoryServiceClient(conn)

	// Every call gets a deadline. It travels to the server in the
	// grpc-timeout header, so the server stops work when the client gives up.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "create":
		return create(ctx, client, rest)
	case "get":
		if len(rest) != 1 {
			return errors.New("usage: get SKU")
		}
		item, err := client.GetItem(ctx, &inventoryv1.GetItemRequest{Sku: rest[0]})
		if err != nil {
			return err
		}
		printItem(item)
		return nil
	case "list":
		return list(ctx, client)
	case "watch":
		return watch(ctx, client, rest)
	case "adjust":
		return adjust(ctx, client, rest)
	case "reserve":
		return reserve(ctx, client, rest)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func create(ctx context.Context, client inventoryv1.InventoryServiceClient, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: create SKU NAME QTY")
	}
	qty, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil {
		return fmt.Errorf("QTY: %w", err)
	}
	item, err := client.CreateItem(ctx, &inventoryv1.CreateItemRequest{Sku: args[0], Name: args[1], InitialQuantity: qty})
	if err != nil {
		return err
	}
	printItem(item)
	return nil
}

func list(ctx context.Context, client inventoryv1.InventoryServiceClient) error {
	stream, err := client.ListItems(ctx, &inventoryv1.ListItemsRequest{})
	if err != nil {
		return err
	}
	for {
		item, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		printItem(item)
	}
}

func watch(ctx context.Context, client inventoryv1.InventoryServiceClient, skus []string) error {
	stream, err := client.WatchStock(ctx, &inventoryv1.WatchStockRequest{Skus: skus})
	if err != nil {
		return err
	}
	for {
		ev, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) {
				return nil // watching until the deadline or Ctrl-C is the normal way to stop
			}
			return err
		}
		fmt.Printf("%s  %-10s %+5d -> %d  (%s)\n", ev.GetAt().AsTime().Format(time.TimeOnly), ev.GetSku(), ev.GetDelta(), ev.GetQuantity(), ev.GetReason())
	}
}

func adjust(ctx context.Context, client inventoryv1.InventoryServiceClient, pairs []string) error {
	stream, err := client.BulkAdjust(ctx)
	if err != nil {
		return err
	}
	for _, p := range pairs {
		sku, n, err := parsePair(p)
		if err != nil {
			return err
		}
		if err := stream.Send(&inventoryv1.AdjustStockRequest{Sku: sku, Delta: n}); err != nil {
			return err
		}
	}
	summary, err := stream.CloseAndRecv()
	if err != nil {
		return err
	}
	fmt.Printf("applied=%d rejected=%d\n", summary.GetApplied(), summary.GetRejected())
	for _, f := range summary.GetFailures() {
		fmt.Printf("  #%d %s: %s\n", f.GetIndex(), f.GetSku(), f.GetReason())
	}
	return nil
}

// reserve sends every request from one goroutine while the main goroutine
// prints responses as they arrive: the two directions of a bidi stream are
// independent.
func reserve(ctx context.Context, client inventoryv1.InventoryServiceClient, pairs []string) error {
	stream, err := client.Reserve(ctx)
	if err != nil {
		return err
	}
	sendErr := make(chan error, 1)
	go func() {
		for i, p := range pairs {
			sku, n, err := parsePair(p)
			if err != nil {
				sendErr <- err
				return
			}
			req := &inventoryv1.ReserveRequest{RequestId: fmt.Sprintf("r%d", i+1), Sku: sku, Quantity: n}
			if err := stream.Send(req); err != nil {
				sendErr <- err
				return
			}
		}
		sendErr <- stream.CloseSend()
	}()

	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return <-sendErr
		}
		if err != nil {
			return err
		}
		if resp.GetOk() {
			fmt.Printf("%s ok, %d left\n", resp.GetRequestId(), resp.GetRemaining())
		} else {
			fmt.Printf("%s rejected: %s\n", resp.GetRequestId(), resp.GetReason())
		}
	}
}

func parsePair(p string) (string, int64, error) {
	sku, num, ok := strings.Cut(p, "=")
	if !ok {
		return "", 0, fmt.Errorf("want SKU=N, got %q", p)
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("%q: %w", p, err)
	}
	return sku, n, nil
}

func printItem(item *inventoryv1.Item) {
	fmt.Printf("%-10s %-24s qty=%-5d updated=%s\n", item.GetSku(), item.GetName(), item.GetQuantity(), item.GetUpdatedAt().AsTime().Format(time.RFC3339))
}
