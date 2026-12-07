package interceptor

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type requestIDCtxKey struct{}

// RequestIDFromContext returns the id assigned by the RequestID interceptor,
// or "" if there is none.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDCtxKey{}).(string)
	return id
}

// UnaryRequestID reuses the caller's x-request-id (so one id follows a request
// across services) or mints one, stores it in the context and echoes it back
// in the response header.
func UnaryRequestID() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx, id := ensureRequestID(ctx)
		_ = grpc.SetHeader(ctx, metadata.Pairs(RequestIDKey, id)) // best effort: header may already be sent
		return handler(ctx, req)
	}
}

// StreamRequestID is the streaming form of UnaryRequestID.
func StreamRequestID() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx, id := ensureRequestID(ss.Context())
		_ = ss.SetHeader(metadata.Pairs(RequestIDKey, id))
		return handler(srv, withContext(ss, ctx))
	}
}

func ensureRequestID(ctx context.Context) (context.Context, string) {
	id := firstValue(ctx, RequestIDKey)
	if id == "" || len(id) > 128 {
		id = newRequestID()
	}
	return context.WithValue(ctx, requestIDCtxKey{}, id), id
}

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails on supported platforms
	return hex.EncodeToString(b[:])
}

// firstValue returns the first incoming metadata value for key, or "".
func firstValue(ctx context.Context, key string) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	if values := md.Get(key); len(values) > 0 {
		return values[0]
	}
	return ""
}
