package logpipe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/065-producer-consumer-pipelines/internal/accesslog"
)

const sample = `2026-12-27T10:00:00Z GET /api/orders 200 10ms
2026-12-27T10:00:01Z GET /healthz 200 1ms
garbage line
2026-12-27T10:00:02Z POST /api/orders 500 90ms
2026-12-27T10:00:03Z GET /api/users 404 20ms
`

func stage(t *testing.T, r Result, name string) (in, out, dropped int64) {
	t.Helper()
	for _, s := range r.Stages {
		if s.Name == name {
			return s.In, s.Out, s.Dropped
		}
	}
	t.Fatalf("no stage %q", name)
	return
}

func TestRunEndToEnd(t *testing.T) {
	cfg := DefaultConfig()
	cfg.BatchSize = 2
	res, err := Run(context.Background(), cfg, ReaderSource(strings.NewReader(sample)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Total != 3 {
		t.Fatalf("total = %d, want 3", res.Report.Total)
	}
	if res.Report.StatusClass["5xx"] != 1 || res.Report.StatusClass["4xx"] != 1 {
		t.Fatalf("status = %v", res.Report.StatusClass)
	}
	if _, _, dropped := stage(t, res, "parse"); dropped != 1 {
		t.Fatalf("parse dropped %d, want 1 malformed", dropped)
	}
	if _, _, dropped := stage(t, res, "exclude"); dropped != 1 {
		t.Fatalf("exclude dropped %d, want 1 healthz", dropped)
	}
	if in, out, _ := stage(t, res, "batch"); in != 3 || out != 2 {
		t.Fatalf("batch in=%d out=%d, want 3 entries in 2 batches", in, out)
	}
}

func TestStrictModeFailsOnMalformedLine(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Strict = true
	_, err := Run(context.Background(), cfg, ReaderSource(strings.NewReader(sample)))
	if !errors.Is(err, accesslog.ErrMalformed) {
		t.Fatalf("err = %v, want ErrMalformed", err)
	}
	if !strings.Contains(err.Error(), `stage "parse"`) {
		t.Fatalf("error should name the failing stage: %v", err)
	}
}

func TestGeneratedRunIsConsistentAcrossWorkerCounts(t *testing.T) {
	var totals []int
	for _, w := range []int{1, 3, 8} {
		cfg := DefaultConfig()
		cfg.Workers = w
		res, err := Run(context.Background(), cfg, GeneratedSource(5000, 99))
		if err != nil {
			t.Fatal(err)
		}
		in, _, _ := stage(t, res, "parse")
		if in != 5000 {
			t.Fatalf("parse saw %d lines, want 5000", in)
		}
		totals = append(totals, res.Report.Total)
	}
	if totals[0] != totals[1] || totals[1] != totals[2] {
		t.Fatalf("totals differ across worker counts: %v", totals)
	}
}

func TestTimeoutStopsSlowPipeline(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ParseDelay = 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	res, err := Run(ctx, cfg, GeneratedSource(1_000_000, 1))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("shutdown took %v; cancellation should be prompt", elapsed)
	}
	if res.Report.Total >= 1_000_000 {
		t.Fatal("expected a partial result")
	}
}

func TestValidate(t *testing.T) {
	cfg := Config{Workers: 0, Buffer: -1, BatchSize: 0, BatchWait: -time.Second}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation errors")
	}
	for _, want := range []string{"workers", "buffer", "batch size", "durations"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
	if _, err := Run(context.Background(), cfg, GeneratedSource(1, 1)); err == nil {
		t.Fatal("Run should reject invalid config")
	}
}
