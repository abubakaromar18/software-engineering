package interceptor

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// ClientMetadata returns client interceptors that attach the bearer token and
// a request id (unless the caller already put one in the outgoing context) to
// every call.
//
// grpc.PerRPCCredentials would be the usual home for the token, but it refuses
// to send credentials over a plaintext connection, and this demo runs without
// TLS. In production, use TLS and PerRPCCredentials.
func ClientMetadata(token string) (grpc.UnaryClientInterceptor, grpc.StreamClientInterceptor) {
	unary := func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		return invoker(decorate(ctx, token), method, req, reply, cc, opts...)
	}
	stream := func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		return streamer(decorate(ctx, token), desc, cc, method, opts...)
	}
	return unary, stream
}

func decorate(ctx context.Context, token string) context.Context {
	md, _ := metadata.FromOutgoingContext(ctx)
	pairs := make([]string, 0, 4)
	if token != "" && len(md.Get(AuthorizationKey)) == 0 {
		pairs = append(pairs, AuthorizationKey, "Bearer "+token)
	}
	if len(md.Get(RequestIDKey)) == 0 {
		pairs = append(pairs, RequestIDKey, newRequestID())
	}
	return metadata.AppendToOutgoingContext(ctx, pairs...)
}
