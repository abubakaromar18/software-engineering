package interceptor

import (
	"context"
	"crypto/subtle"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Authenticator checks "authorization: Bearer <token>" metadata against a set
// of accepted tokens. Methods whose full name starts with one of the public
// prefixes (e.g. the health service, so load balancers can probe) skip the check.
type Authenticator struct {
	tokens         [][]byte
	publicPrefixes []string
}

// NewAuthenticator builds an Authenticator. With no tokens every protected
// call is rejected: failing closed is safer than an empty config meaning "open".
func NewAuthenticator(tokens []string, publicPrefixes ...string) *Authenticator {
	a := &Authenticator{publicPrefixes: publicPrefixes}
	for _, t := range tokens {
		if t != "" {
			a.tokens = append(a.tokens, []byte(t))
		}
	}
	return a
}

// Unary returns the unary server interceptor.
func (a *Authenticator) Unary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if err := a.check(ctx, info.FullMethod); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

// Stream returns the stream server interceptor. Authentication happens once,
// when the stream opens.
func (a *Authenticator) Stream() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if err := a.check(ss.Context(), info.FullMethod); err != nil {
			return err
		}
		return handler(srv, ss)
	}
}

func (a *Authenticator) check(ctx context.Context, method string) error {
	for _, prefix := range a.publicPrefixes {
		if strings.HasPrefix(method, prefix) {
			return nil
		}
	}
	header := firstValue(ctx, AuthorizationKey)
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "bearer") || token == "" {
		return status.Error(codes.Unauthenticated, "missing bearer token")
	}
	for _, valid := range a.tokens {
		// Constant-time compare so response timing does not reveal how much
		// of a guessed token was right.
		if subtle.ConstantTimeCompare([]byte(token), valid) == 1 {
			return nil
		}
	}
	return status.Error(codes.Unauthenticated, "invalid bearer token")
}
