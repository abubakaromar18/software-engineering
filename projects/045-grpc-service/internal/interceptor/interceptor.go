// Package interceptor holds gRPC middleware. Each concern (request ids,
// logging, panic recovery, authentication, deadlines) is a separate
// interceptor with a unary and a stream form, so they can be tested alone and
// composed in any order with grpc.ChainUnaryInterceptor / ChainStreamInterceptor.
package interceptor

import (
	"context"

	"google.golang.org/grpc"
)

// Metadata keys shared by the server and client interceptors.
const (
	RequestIDKey     = "x-request-id"
	AuthorizationKey = "authorization"
)

// wrappedStream lets a stream interceptor hand a derived context to the
// handler, which grpc.ServerStream does not allow directly.
type wrappedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedStream) Context() context.Context { return w.ctx }

func withContext(ss grpc.ServerStream, ctx context.Context) grpc.ServerStream {
	return &wrappedStream{ServerStream: ss, ctx: ctx}
}
