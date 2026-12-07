package interceptor

import (
	"context"
	"time"

	"google.golang.org/grpc"
)

// UnaryDeadline bounds how long a unary call may run.
//
//   - A call that arrives without a deadline gets defaultTimeout, so a client
//     that forgot to set one cannot tie up a handler forever.
//   - A call whose deadline is further away than maxTimeout is capped to it.
//   - A tighter client deadline is left alone; it already propagates through
//     the context to every downstream call the handler makes.
//
// Streams are deliberately not wrapped: WatchStock is meant to stay open for
// hours, and its lifetime is the client's to decide.
func UnaryDeadline(defaultTimeout, maxTimeout time.Duration) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx, cancel := boundDeadline(ctx, time.Now(), defaultTimeout, maxTimeout)
		defer cancel()
		return handler(ctx, req)
	}
}

func boundDeadline(ctx context.Context, now time.Time, defaultTimeout, maxTimeout time.Duration) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	switch {
	case !ok && defaultTimeout > 0:
		return context.WithDeadline(ctx, now.Add(defaultTimeout))
	case ok && maxTimeout > 0 && deadline.Sub(now) > maxTimeout:
		return context.WithDeadline(ctx, now.Add(maxTimeout))
	default:
		return ctx, func() {}
	}
}
