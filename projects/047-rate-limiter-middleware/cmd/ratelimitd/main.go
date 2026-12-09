// Command ratelimitd is a small demo API protected by the rate-limiter
// middleware. Pick the algorithm and budget with flags (or RATELIMIT_*
// environment variables) and hammer it with curl to watch the headers.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/047-rate-limiter-middleware/limiter"
	"github.com/abubakaromar18/software-engineering/projects/047-rate-limiter-middleware/middleware"
)

type config struct {
	addr       string
	limiter    limiter.Config
	keyHeader  string
	trustProxy bool
	maxDelay   time.Duration
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := parseConfig(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := run(cfg, logger); err != nil {
		logger.Error("server failed", "err", err)
		os.Exit(1)
	}
}

// parseConfig reads flags, falling back to RATELIMIT_* environment variables
// for defaults so the binary is easy to configure in a container.
func parseConfig(args []string) (config, error) {
	fs := flag.NewFlagSet("ratelimitd", flag.ContinueOnError)
	var (
		cfg  config
		algo string
	)
	fs.StringVar(&cfg.addr, "addr", envString("RATELIMIT_ADDR", ":8080"), "listen address")
	fs.StringVar(&algo, "algorithm", envString("RATELIMIT_ALGORITHM", string(limiter.TokenBucketAlgorithm)),
		"token-bucket | leaky-bucket | sliding-log | sliding-counter")
	fs.IntVar(&cfg.limiter.Rate.Limit, "limit", envInt("RATELIMIT_LIMIT", 5), "requests allowed per period")
	fs.DurationVar(&cfg.limiter.Rate.Period, "period", envDuration("RATELIMIT_PERIOD", 10*time.Second), "rate period")
	fs.IntVar(&cfg.limiter.Burst, "burst", envInt("RATELIMIT_BURST", 5), "bucket size (bucket algorithms only)")
	fs.StringVar(&cfg.keyHeader, "key-header", envString("RATELIMIT_KEY_HEADER", ""), "limit by this header (e.g. X-API-Key) instead of client IP")
	fs.BoolVar(&cfg.trustProxy, "trust-proxy", false, "use X-Forwarded-For for the client IP (only behind a trusted proxy)")
	fs.DurationVar(&cfg.maxDelay, "max-delay", 5*time.Second, "longest a shaped (leaky-bucket) request may be held")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	cfg.limiter.Algorithm = limiter.Algorithm(algo)
	return cfg, nil
}

func run(cfg config, logger *slog.Logger) error {
	lim, err := limiter.New(cfg.limiter)
	if err != nil {
		return err
	}
	key := middleware.ByClientIP(cfg.trustProxy)
	if cfg.keyHeader != "" {
		key = middleware.ByHeader(cfg.keyHeader)
	}
	limit, err := middleware.New(middleware.Options{
		Limiter:  lim,
		Key:      key,
		Exempt:   func(r *http.Request) bool { return r.URL.Path == "/healthz" },
		MaxDelay: cfg.maxDelay,
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           limit(routes()),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.addr, "algorithm", cfg.limiter.Algorithm,
			"rate", cfg.limiter.Rate.String(), "burst", cfg.limiter.Burst)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		if err := <-errCh; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/time", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"now": time.Now().UTC().Format(time.RFC3339Nano)})
	})
	return mux
}

func envString(name, fallback string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return fallback
}

func envInt(name string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return fallback
}

func envDuration(name string, fallback time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(name)); err == nil {
		return v
	}
	return fallback
}
