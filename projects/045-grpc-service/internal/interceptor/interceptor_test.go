package interceptor

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func incoming(pairs ...string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(pairs...))
}

func okHandler(context.Context, any) (any, error) { return "ok", nil }

func TestAuthenticator(t *testing.T) {
	auth := NewAuthenticator([]string{"s3cret", "other"}, "/grpc.health.v1.Health/")
	unary := auth.Unary()

	cases := []struct {
		name   string
		ctx    context.Context
		method string
		want   codes.Code
	}{
		{"no metadata", context.Background(), "/inv/Get", codes.Unauthenticated},
		{"wrong scheme", incoming(AuthorizationKey, "Basic s3cret"), "/inv/Get", codes.Unauthenticated},
		{"empty token", incoming(AuthorizationKey, "Bearer "), "/inv/Get", codes.Unauthenticated},
		{"wrong token", incoming(AuthorizationKey, "Bearer nope"), "/inv/Get", codes.Unauthenticated},
		{"valid token", incoming(AuthorizationKey, "Bearer s3cret"), "/inv/Get", codes.OK},
		{"second valid token, lowercase scheme", incoming(AuthorizationKey, "bearer other"), "/inv/Get", codes.OK},
		{"public method", context.Background(), "/grpc.health.v1.Health/Check", codes.OK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := unary(tc.ctx, nil, &grpc.UnaryServerInfo{FullMethod: tc.method}, okHandler)
			if got := status.Code(err); got != tc.want {
				t.Fatalf("code = %s, want %s (err %v)", got, tc.want, err)
			}
		})
	}
}

func TestAuthenticatorWithNoTokensFailsClosed(t *testing.T) {
	auth := NewAuthenticator(nil)
	_, err := auth.Unary()(incoming(AuthorizationKey, "Bearer anything"), nil, &grpc.UnaryServerInfo{FullMethod: "/x/Y"}, okHandler)
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got %v", err)
	}
}

func TestBoundDeadline(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	withDeadline := func(d time.Duration) context.Context {
		ctx, cancel := context.WithDeadline(context.Background(), now.Add(d))
		t.Cleanup(cancel)
		return ctx
	}

	cases := []struct {
		name string
		ctx  context.Context
		want time.Duration // remaining after bounding; 0 = no deadline
	}{
		{"no deadline gets default", context.Background(), 5 * time.Second},
		{"tight client deadline kept", withDeadline(time.Second), time.Second},
		{"long client deadline capped", withDeadline(time.Hour), 30 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := boundDeadline(tc.ctx, now, 5*time.Second, 30*time.Second)
			defer cancel()
			dl, ok := ctx.Deadline()
			if !ok {
				t.Fatal("expected a deadline")
			}
			if got := dl.Sub(now); got != tc.want {
				t.Fatalf("remaining = %s, want %s", got, tc.want)
			}
		})
	}

	ctx, cancel := boundDeadline(context.Background(), now, 0, 0)
	defer cancel()
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("zero default should leave the context without a deadline")
	}
}

func TestUnaryDeadlineReachesHandler(t *testing.T) {
	var sawDeadline bool
	handler := func(ctx context.Context, _ any) (any, error) {
		_, sawDeadline = ctx.Deadline()
		return nil, nil
	}
	if _, err := UnaryDeadline(time.Second, time.Minute)(context.Background(), nil, &grpc.UnaryServerInfo{}, handler); err != nil {
		t.Fatal(err)
	}
	if !sawDeadline {
		t.Fatal("handler context should carry the default deadline")
	}
}

func TestRecoveryTurnsPanicIntoInternal(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))

	panicky := func(context.Context, any) (any, error) { panic("boom") }
	_, err := UnaryRecovery(log)(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/x/Boom"}, panicky)
	if status.Code(err) != codes.Internal || strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v; want Internal without the panic text", err)
	}
	if !strings.Contains(logs.String(), "boom") || !strings.Contains(logs.String(), "/x/Boom") {
		t.Fatalf("panic not logged: %s", logs.String())
	}

	streamPanic := func(any, grpc.ServerStream) error { panic("stream boom") }
	err = StreamRecovery(log)(nil, &fakeStream{ctx: context.Background()}, &grpc.StreamServerInfo{FullMethod: "/x/S"}, streamPanic)
	if status.Code(err) != codes.Internal {
		t.Fatalf("stream: got %v", err)
	}
}

func TestRequestIDReusedOrGenerated(t *testing.T) {
	ctx, id := ensureRequestID(incoming(RequestIDKey, "abc-123"))
	if id != "abc-123" || RequestIDFromContext(ctx) != "abc-123" {
		t.Fatalf("caller id not reused: %q", id)
	}
	ctx, id = ensureRequestID(context.Background())
	if len(id) != 16 || RequestIDFromContext(ctx) != id {
		t.Fatalf("generated id = %q", id)
	}
	_, id = ensureRequestID(incoming(RequestIDKey, strings.Repeat("x", 500)))
	if len(id) != 16 {
		t.Fatal("oversized caller id should be replaced")
	}
}

func TestStreamRequestIDWrapsContext(t *testing.T) {
	var got string
	handler := func(_ any, ss grpc.ServerStream) error {
		got = RequestIDFromContext(ss.Context())
		return nil
	}
	fs := &fakeStream{ctx: incoming(RequestIDKey, "stream-1")}
	if err := StreamRequestID()(nil, fs, &grpc.StreamServerInfo{}, handler); err != nil {
		t.Fatal(err)
	}
	if got != "stream-1" || fs.header.Get(RequestIDKey)[0] != "stream-1" {
		t.Fatalf("handler saw %q, header %v", got, fs.header)
	}
}

func TestLoggingLevels(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	fail := func(context.Context, any) (any, error) { return nil, status.Error(codes.Unavailable, "down") }
	_, _ = UnaryLogging(log)(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/x/Down"}, fail)
	_, _ = UnaryLogging(log)(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/x/Up"}, okHandler)
	out := logs.String()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "code=Unavailable") ||
		!strings.Contains(out, "level=INFO") || !strings.Contains(out, "code=OK") {
		t.Fatalf("unexpected log output:\n%s", out)
	}
}

func TestClientDecorate(t *testing.T) {
	md, _ := metadata.FromOutgoingContext(decorate(context.Background(), "tok"))
	if md.Get(AuthorizationKey)[0] != "Bearer tok" || len(md.Get(RequestIDKey)[0]) != 16 {
		t.Fatalf("metadata = %v", md)
	}

	// Values the caller set explicitly win.
	ctx := metadata.AppendToOutgoingContext(context.Background(), RequestIDKey, "mine", AuthorizationKey, "Bearer x")
	md, _ = metadata.FromOutgoingContext(decorate(ctx, "tok"))
	if len(md.Get(RequestIDKey)) != 1 || md.Get(RequestIDKey)[0] != "mine" || md.Get(AuthorizationKey)[0] != "Bearer x" {
		t.Fatalf("metadata = %v", md)
	}
}

// fakeStream is the minimum grpc.ServerStream the interceptors touch.
type fakeStream struct {
	grpc.ServerStream
	ctx    context.Context
	header metadata.MD
}

func (f *fakeStream) Context() context.Context { return f.ctx }
func (f *fakeStream) SetHeader(md metadata.MD) error {
	f.header = metadata.Join(f.header, md)
	return nil
}
