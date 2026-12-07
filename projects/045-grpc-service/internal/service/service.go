// Package service is the gRPC transport layer for the inventory domain. It
// converts protobuf messages to domain calls and domain errors to status codes.
package service

import (
	"context"
	"errors"
	"io"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	inventoryv1 "github.com/abubakaromar18/software-engineering/projects/045-grpc-service/gen/inventory/v1"
	"github.com/abubakaromar18/software-engineering/projects/045-grpc-service/internal/inventory"
)

// Inventory implements inventoryv1.InventoryServiceServer.
type Inventory struct {
	inventoryv1.UnimplementedInventoryServiceServer

	store       *inventory.Store
	watchBuffer int
}

// New builds the service. watchBuffer bounds how many events a WatchStock
// stream may have queued before it is cut off as too slow.
func New(store *inventory.Store, watchBuffer int) *Inventory {
	return &Inventory{store: store, watchBuffer: watchBuffer}
}

// CreateItem registers a new SKU.
func (s *Inventory) CreateItem(ctx context.Context, req *inventoryv1.CreateItemRequest) (*inventoryv1.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	item, err := s.store.Create(req.GetSku(), req.GetName(), req.GetInitialQuantity())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProtoItem(item), nil
}

// GetItem returns one SKU.
func (s *Inventory) GetItem(ctx context.Context, req *inventoryv1.GetItemRequest) (*inventoryv1.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	item, err := s.store.Get(req.GetSku())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProtoItem(item), nil
}

// ListItems streams a snapshot of the catalog, one message per item. Streaming
// keeps memory flat on both sides however large the catalog grows.
func (s *Inventory) ListItems(_ *inventoryv1.ListItemsRequest, stream grpc.ServerStreamingServer[inventoryv1.Item]) error {
	for _, item := range s.store.List() {
		if err := stream.Send(toProtoItem(item)); err != nil {
			return err // client went away or deadline passed; status already set by grpc
		}
	}
	return nil
}

// WatchStock streams stock changes until the client leaves or lags.
func (s *Inventory) WatchStock(req *inventoryv1.WatchStockRequest, stream grpc.ServerStreamingServer[inventoryv1.StockEvent]) error {
	sub := s.store.Subscribe(s.watchBuffer, req.GetSkus()...)
	defer sub.Close()
	ctx := stream.Context()

	for {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case ev, open := <-sub.Events():
			if !open {
				if sub.Lagged() {
					return status.Error(codes.ResourceExhausted, "watcher fell behind the event stream; resubscribe and re-read current stock")
				}
				return nil
			}
			if err := stream.Send(toProtoEvent(ev)); err != nil {
				return err
			}
		}
	}
}

// BulkAdjust applies a client stream of adjustments. Individual failures are
// reported in the summary rather than aborting the whole stream: one bad SKU in
// a 10,000-line stock count should not discard the other 9,999.
func (s *Inventory) BulkAdjust(stream grpc.ClientStreamingServer[inventoryv1.AdjustStockRequest, inventoryv1.BulkAdjustSummary]) error {
	summary := &inventoryv1.BulkAdjustSummary{}
	for index := int32(0); ; index++ {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return stream.SendAndClose(summary)
		}
		if err != nil {
			return err
		}
		if _, err := s.store.Adjust(req.GetSku(), req.GetDelta()); err != nil {
			summary.Rejected++
			summary.Failures = append(summary.Failures, &inventoryv1.AdjustFailure{
				Index: index, Sku: req.GetSku(), Reason: err.Error(),
			})
			continue
		}
		summary.Applied++
	}
}

// Reserve answers each reservation request on the same bidirectional stream.
// Business failures (not enough stock) are ordinary responses with ok=false;
// only transport problems end the stream.
func (s *Inventory) Reserve(stream grpc.BidiStreamingServer[inventoryv1.ReserveRequest, inventoryv1.ReserveResponse]) error {
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		resp := &inventoryv1.ReserveResponse{RequestId: req.GetRequestId(), Ok: true}
		item, err := s.store.Reserve(req.GetSku(), req.GetQuantity())
		if err != nil {
			resp.Ok = false
			resp.Reason = err.Error()
		}
		resp.Remaining = item.Quantity
		if err := stream.Send(resp); err != nil {
			return err
		}
	}
}

// toStatus maps domain errors onto the gRPC status codes clients branch on.
func toStatus(err error) error {
	switch {
	case errors.Is(err, inventory.ErrInvalidArgument):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, inventory.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, inventory.ErrAlreadyExists):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, inventory.ErrInsufficientStock):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		// Never leak internal error text to clients.
		return status.Error(codes.Internal, "internal error")
	}
}

func toProtoItem(item inventory.Item) *inventoryv1.Item {
	return &inventoryv1.Item{
		Sku:       item.SKU,
		Name:      item.Name,
		Quantity:  item.Quantity,
		UpdatedAt: timestamppb.New(item.UpdatedAt),
	}
}

func toProtoEvent(ev inventory.Event) *inventoryv1.StockEvent {
	return &inventoryv1.StockEvent{
		Sku:      ev.SKU,
		Delta:    ev.Delta,
		Quantity: ev.Quantity,
		Reason:   toProtoReason(ev.Reason),
		At:       timestamppb.New(ev.At),
	}
}

func toProtoReason(r inventory.Reason) inventoryv1.StockEventReason {
	switch r {
	case inventory.ReasonCreated:
		return inventoryv1.StockEventReason_STOCK_EVENT_REASON_CREATED
	case inventory.ReasonAdjusted:
		return inventoryv1.StockEventReason_STOCK_EVENT_REASON_ADJUSTED
	case inventory.ReasonReserved:
		return inventoryv1.StockEventReason_STOCK_EVENT_REASON_RESERVED
	default:
		return inventoryv1.StockEventReason_STOCK_EVENT_REASON_UNSPECIFIED
	}
}
