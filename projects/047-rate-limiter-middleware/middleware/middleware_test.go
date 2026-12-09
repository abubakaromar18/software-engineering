package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/047-rate-limiter-middleware/limiter"
)

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte("ok"))
})

func newClock() *limiter.FakeClock {
	return limiter.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}

func tokenBucket(t *testing.T, clk limiter.Clock, limit, burst int) limiter.Limiter {
	t.Helper()
	l, err := limiter.NewTokenBucket(limiter.Rate{Limit: limit, Period: time.Second}, burst, limiter.WithClock(clk))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func mustWrap(t *testing.T, opts Options) http.Handler {
	t.Helper()
	mw, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return mw(okHandler)
}

func get(h http.Handler, remote string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	req.RemoteAddr = remote
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRejectsWith429AndHeaders(t *testing.T) {
	clk := newClock()
	h := mustWrap(t, Options{Limiter: tokenBucket(t, clk, 1, 2)})

	for i, wantRemaining := range []string{"1", "0"} {
		rec := get(h, "10.0.0.1:5555", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d, want 200", i, rec.Code)
		}
		if got := rec.Header().Get(HeaderRemaining); got != wantRemaining {
			t.Fatalf("request %d: %s = %q, want %q", i, HeaderRemaining, got, wantRemaining)
		}
		if got := rec.Header().Get(HeaderLimit); got != "2" {
			t.Fatalf("%s = %q, want 2", HeaderLimit, got)
		}
	}

	rec := get(h, "10.0.0.1:5555", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", rec.Code)
	}
	if got := rec.Header().Get(HeaderRetryAfter); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
	var body errorBody
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	if body.Error != "rate_limited" || body.RetryAfterSeconds != 1 {
		t.Fatalf("body = %+v", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}

	clk.Advance(time.Second)
	if rec := get(h, "10.0.0.1:5555", nil); rec.Code != http.StatusOK {
		t.Fatalf("after refill status %d, want 200", rec.Code)
	}
}

func TestClientsAreLimitedSeparately(t *testing.T) {
	h := mustWrap(t, Options{Limiter: tokenBucket(t, newClock(), 1, 1)})
	get(h, "10.0.0.1:1", nil)
	if rec := get(h, "10.0.0.1:2", nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("same IP, different port: status %d, want 429", rec.Code)
	}
	if rec := get(h, "10.0.0.2:1", nil); rec.Code != http.StatusOK {
		t.Fatalf("different IP: status %d, want 200", rec.Code)
	}
}

func TestForwardedForOnlyWhenTrusted(t *testing.T) {
	spoof := map[string]string{"X-Forwarded-For": "203.0.113.7"}

	untrusted := mustWrap(t, Options{Limiter: tokenBucket(t, newClock(), 1, 1), Key: ByClientIP(false)})
	get(untrusted, "10.0.0.1:1", map[string]string{"X-Forwarded-For": "198.51.100.1"})
	if rec := get(untrusted, "10.0.0.1:1", spoof); rec.Code != http.StatusTooManyRequests {
		t.Fatal("untrusted mode must ignore X-Forwarded-For, so a spoofed header cannot reset the limit")
	}

	trusted := mustWrap(t, Options{Limiter: tokenBucket(t, newClock(), 1, 1), Key: ByClientIP(true)})
	get(trusted, "10.0.0.1:1", map[string]string{"X-Forwarded-For": "198.51.100.1, 10.0.0.1"})
	if rec := get(trusted, "10.0.0.1:1", spoof); rec.Code != http.StatusOK {
		t.Fatal("trusted mode should key on the forwarded client, not the proxy")
	}
}

func TestByHeaderRequiresKey(t *testing.T) {
	h := mustWrap(t, Options{Limiter: tokenBucket(t, newClock(), 1, 1), Key: ByHeader("X-API-Key")})
	if rec := get(h, "10.0.0.1:1", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing key: status %d, want 400", rec.Code)
	}
	if rec := get(h, "10.0.0.1:1", map[string]string{"X-API-Key": "alpha"}); rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	// Same IP, different API key: separate budget.
	if rec := get(h, "10.0.0.1:1", map[string]string{"X-API-Key": "beta"}); rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
}

func TestExemptBypassesLimiting(t *testing.T) {
	h := mustWrap(t, Options{
		Limiter: tokenBucket(t, newClock(), 1, 1),
		Exempt:  func(r *http.Request) bool { return r.Header.Get("X-Health") == "1" },
	})
	for range 5 {
		if rec := get(h, "10.0.0.1:1", map[string]string{"X-Health": "1"}); rec.Code != http.StatusOK {
			t.Fatalf("exempt request got %d", rec.Code)
		}
	}
	if rec := get(h, "10.0.0.1:1", nil); rec.Code != http.StatusOK {
		t.Fatal("exempt requests must not consume budget")
	}
}

// shapingSetup builds the middleware around a leaky bucket (1 per 100ms,
// queue of 3) and records requested sleeps instead of sleeping.
func shapingSetup(t *testing.T, maxDelay time.Duration, sleepErr error) (http.Handler, *[]time.Duration) {
	t.Helper()
	lb, err := limiter.NewLeakyBucket(limiter.Rate{Limit: 10, Period: time.Second}, 3, limiter.WithClock(newClock()))
	if err != nil {
		t.Fatal(err)
	}
	rl, err := newRateLimiter(Options{Limiter: lb, MaxDelay: maxDelay})
	if err != nil {
		t.Fatal(err)
	}
	var slept []time.Duration
	rl.sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return sleepErr
	}
	return rl.wrap(okHandler), &slept
}

func TestShapingDelaysRequests(t *testing.T) {
	h, slept := shapingSetup(t, 0, nil)
	for range 3 {
		if rec := get(h, "10.0.0.1:1", nil); rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
	}
	want := []time.Duration{100 * time.Millisecond, 200 * time.Millisecond}
	if len(*slept) != 2 || (*slept)[0] != want[0] || (*slept)[1] != want[1] {
		t.Fatalf("slept %v, want %v (first request goes straight through)", *slept, want)
	}
	if rec := get(h, "10.0.0.1:1", nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("queue full: status %d, want 429", rec.Code)
	}
}

func TestShapingRespectsMaxDelay(t *testing.T) {
	h, _ := shapingSetup(t, 150*time.Millisecond, nil)
	get(h, "10.0.0.1:1", nil) // delay 0
	get(h, "10.0.0.1:1", nil) // delay 100ms
	rec := get(h, "10.0.0.1:1", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("delay 200ms over MaxDelay 150ms: status %d, want 429", rec.Code)
	}
}

func TestShapingStopsWhenClientCancels(t *testing.T) {
	h, _ := shapingSetup(t, 0, context.Canceled)
	get(h, "10.0.0.1:1", nil)
	rec := get(h, "10.0.0.1:1", nil)
	// The downstream handler writes "ok"; it must not run for a request
	// whose client disconnected while queued.
	if rec.Body.String() == "ok" {
		t.Fatal("handler ran after the client cancelled")
	}
}

func TestRealSleepHonoursContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := realSleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if err := realSleep(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestNewValidatesOptions(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("missing limiter should be an error")
	}
	if _, err := New(Options{Limiter: tokenBucket(t, newClock(), 1, 1), MaxDelay: -1}); err == nil {
		t.Fatal("negative MaxDelay should be an error")
	}
}
