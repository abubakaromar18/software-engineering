// Package middleware adapts a limiter.Limiter into net/http middleware that
// rejects excess requests with 429 Too Many Requests, advertises the client's
// budget in RateLimit-* headers, and (for shaping limiters) delays requests.
package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/047-rate-limiter-middleware/limiter"
)

// Header names. RateLimit-* follow the IETF "RateLimit header fields for
// HTTP" draft; Retry-After is standard HTTP (RFC 9110).
const (
	HeaderLimit      = "RateLimit-Limit"
	HeaderRemaining  = "RateLimit-Remaining"
	HeaderReset      = "RateLimit-Reset"
	HeaderRetryAfter = "Retry-After"
)

// Options configures the middleware.
type Options struct {
	// Limiter makes the admission decision. Required.
	Limiter limiter.Limiter
	// Key identifies the client. Defaults to ByClientIP(false).
	Key KeyFunc
	// Exempt, if set, lets matching requests bypass limiting (health checks).
	Exempt func(*http.Request) bool
	// OnKeyError writes the response when Key fails.
	// Defaults to 400 Bad Request with a JSON error body.
	OnKeyError func(w http.ResponseWriter, r *http.Request, err error)
	// MaxDelay caps how long a shaping limiter may hold a request. A
	// decision with a longer Delay is rejected instead, so a slow queue
	// cannot pin handler goroutines indefinitely. Zero means no cap.
	MaxDelay time.Duration
}

// sleeper waits for d or until ctx is done. It is a field so tests can make
// shaping instant.
type sleeper func(ctx context.Context, d time.Duration) error

func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type rateLimiter struct {
	opts  Options
	sleep sleeper
}

// New validates opts and returns the middleware.
func New(opts Options) (func(http.Handler) http.Handler, error) {
	rl, err := newRateLimiter(opts)
	if err != nil {
		return nil, err
	}
	return rl.wrap, nil
}

func newRateLimiter(opts Options) (*rateLimiter, error) {
	if opts.Limiter == nil {
		return nil, errors.New("middleware: Options.Limiter is required")
	}
	if opts.MaxDelay < 0 {
		return nil, errors.New("middleware: Options.MaxDelay must not be negative")
	}
	if opts.Key == nil {
		opts.Key = ByClientIP(false)
	}
	if opts.OnKeyError == nil {
		opts.OnKeyError = defaultKeyError
	}
	return &rateLimiter{opts: opts, sleep: realSleep}, nil
}

func (rl *rateLimiter) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rl.opts.Exempt != nil && rl.opts.Exempt(r) {
			next.ServeHTTP(w, r)
			return
		}

		key, err := rl.opts.Key(r)
		if err != nil {
			rl.opts.OnKeyError(w, r, err)
			return
		}

		d := rl.opts.Limiter.Allow(key)
		if d.Allowed && rl.opts.MaxDelay > 0 && d.Delay > rl.opts.MaxDelay {
			// Note: the limiter already reserved a slot for this request.
			// Over-rejecting here is the safe direction to err.
			d.Allowed = false
			d.RetryAfter = d.Delay - rl.opts.MaxDelay
		}

		writeHeaders(w.Header(), d)
		if !d.Allowed {
			writeTooManyRequests(w, d)
			return
		}

		if d.Delay > 0 {
			if err := rl.sleep(r.Context(), d.Delay); err != nil {
				return // client went away while queued; nothing to write to
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ceilSeconds renders a duration as whole seconds, rounding up so clients
// never retry too early. HTTP headers carry integer seconds.
func ceilSeconds(d time.Duration) string {
	return strconv.FormatInt(int64(math.Ceil(d.Seconds())), 10)
}

func writeHeaders(h http.Header, d limiter.Decision) {
	h.Set(HeaderLimit, strconv.Itoa(d.Limit))
	h.Set(HeaderRemaining, strconv.Itoa(d.Remaining))
	h.Set(HeaderReset, ceilSeconds(d.ResetAfter))
}

type errorBody struct {
	Error             string `json:"error"`
	Message           string `json:"message"`
	RetryAfterSeconds int64  `json:"retry_after_seconds,omitempty"`
}

func writeTooManyRequests(w http.ResponseWriter, d limiter.Decision) {
	retry := int64(math.Ceil(d.RetryAfter.Seconds()))
	w.Header().Set(HeaderRetryAfter, strconv.FormatInt(retry, 10))
	writeJSON(w, http.StatusTooManyRequests, errorBody{
		Error:             "rate_limited",
		Message:           "too many requests; retry after the indicated delay",
		RetryAfterSeconds: retry,
	})
}

func defaultKeyError(w http.ResponseWriter, _ *http.Request, err error) {
	writeJSON(w, http.StatusBadRequest, errorBody{Error: "bad_request", Message: err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // the status is already sent; nothing useful to do on error
}
