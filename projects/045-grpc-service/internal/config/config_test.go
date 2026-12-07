package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"INVENTORY_TOKENS": "a, b ,,"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":50051" || cfg.DefaultTimeout != 5*time.Second || cfg.WatchBuffer != 64 {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	if strings.Join(cfg.Tokens, "|") != "a|b" {
		t.Fatalf("tokens = %q", cfg.Tokens)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"INVENTORY_ADDR":            "127.0.0.1:9000",
		"INVENTORY_TOKENS":          "t",
		"INVENTORY_DEFAULT_TIMEOUT": "2s",
		"INVENTORY_MAX_TIMEOUT":     "1m",
		"INVENTORY_WATCH_BUFFER":    "8",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Addr: "127.0.0.1:9000", Tokens: []string{"t"}, DefaultTimeout: 2 * time.Second, MaxTimeout: time.Minute, WatchBuffer: 8}
	if cfg.Addr != want.Addr || cfg.DefaultTimeout != want.DefaultTimeout || cfg.MaxTimeout != want.MaxTimeout || cfg.WatchBuffer != want.WatchBuffer {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(env(map[string]string{
		"INVENTORY_DEFAULT_TIMEOUT": "soon",
		"INVENTORY_WATCH_BUFFER":    "0",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"INVENTORY_TOKENS", "INVENTORY_DEFAULT_TIMEOUT", "INVENTORY_WATCH_BUFFER"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestLoadRejectsDefaultAboveMax(t *testing.T) {
	_, err := Load(env(map[string]string{"INVENTORY_TOKENS": "t", "INVENTORY_DEFAULT_TIMEOUT": "1m", "INVENTORY_MAX_TIMEOUT": "10s"}))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("got %v", err)
	}
}
