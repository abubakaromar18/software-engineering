// Package config loads server settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Config is everything the server needs to start.
type Config struct {
	Addr           string        // listen address, e.g. ":50051"
	Tokens         []string      // accepted bearer tokens
	DefaultTimeout time.Duration // applied to unary calls that arrive without a deadline
	MaxTimeout     time.Duration // upper bound on any unary call's deadline
	WatchBuffer    int           // events a WatchStock stream may queue before it is dropped
}

// Defaults are used for any variable that is not set.
var Defaults = Config{
	Addr:           ":50051",
	DefaultTimeout: 5 * time.Second,
	MaxTimeout:     30 * time.Second,
	WatchBuffer:    64,
}

// Load reads INVENTORY_* variables through getenv (os.Getenv in production, a
// map lookup in tests) and validates the result.
func Load(getenv func(string) string) (Config, error) {
	cfg := Defaults
	var errs []error

	if v := getenv("INVENTORY_ADDR"); v != "" {
		cfg.Addr = v
	}
	for _, t := range strings.Split(getenv("INVENTORY_TOKENS"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			cfg.Tokens = append(cfg.Tokens, t)
		}
	}
	cfg.DefaultTimeout = duration(getenv, "INVENTORY_DEFAULT_TIMEOUT", cfg.DefaultTimeout, &errs)
	cfg.MaxTimeout = duration(getenv, "INVENTORY_MAX_TIMEOUT", cfg.MaxTimeout, &errs)
	if v := getenv("INVENTORY_WATCH_BUFFER"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			errs = append(errs, fmt.Errorf("INVENTORY_WATCH_BUFFER: want a positive integer, got %q", v))
		} else {
			cfg.WatchBuffer = n
		}
	}

	if len(cfg.Tokens) == 0 {
		errs = append(errs, errors.New("INVENTORY_TOKENS: at least one token is required"))
	}
	if cfg.DefaultTimeout > cfg.MaxTimeout {
		errs = append(errs, fmt.Errorf("default timeout %s exceeds max timeout %s", cfg.DefaultTimeout, cfg.MaxTimeout))
	}
	return cfg, errors.Join(errs...)
}

func duration(getenv func(string) string, key string, fallback time.Duration, errs *[]error) time.Duration {
	v := getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s: want a positive duration like 5s, got %q", key, v))
		return fallback
	}
	return d
}
