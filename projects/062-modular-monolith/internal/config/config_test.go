package config

import (
	"log/slog"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" || cfg.Seed || cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 10*time.Second {
		t.Fatalf("defaults = %+v", cfg)
	}
}

func TestOverridesAndErrors(t *testing.T) {
	cfg, err := Load(env(map[string]string{"ADDR": ":9000", "SEED": "true", "LOG_LEVEL": "debug", "SHUTDOWN_TIMEOUT": "2s"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":9000" || !cfg.Seed || cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 2*time.Second {
		t.Fatalf("cfg = %+v", cfg)
	}
	for _, bad := range []map[string]string{{"SEED": "maybe"}, {"LOG_LEVEL": "loud"}, {"SHUTDOWN_TIMEOUT": "-1s"}} {
		if _, err := Load(env(bad)); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}
