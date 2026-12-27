// Package logpipe wires the generic pipeline stages into a concrete
// application: read access-log lines, parse them on a worker pool, drop
// excluded paths, batch, and aggregate into a report.
//
//	read ──▶ parse ×N ──▶ exclude ──▶ batch ──▶ aggregate
//	      (bounded)   (bounded)   (bounded)
//
// Keeping the wiring here (rather than in main) makes the whole application
// testable end to end with in-memory input.
package logpipe

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/065-producer-consumer-pipelines/internal/accesslog"
	"github.com/abubakaromar18/software-engineering/projects/065-producer-consumer-pipelines/pipeline"
)

// Config holds every tunable of the application pipeline.
type Config struct {
	Workers         int           // parse-stage fan-out
	Buffer          int           // capacity of each inter-stage channel
	BatchSize       int           // entries per aggregation batch
	BatchWait       time.Duration // max time a partial batch may wait
	ExcludePrefixes []string      // paths to drop, e.g. "/healthz"
	ParseDelay      time.Duration // simulated per-line cost (I/O, enrichment)
	Strict          bool          // fail on the first malformed line instead of skipping it
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		Workers:         4,
		Buffer:          64,
		BatchSize:       256,
		BatchWait:       50 * time.Millisecond,
		ExcludePrefixes: []string{"/healthz"},
	}
}

// Validate reports configuration errors before any goroutine starts.
func (c Config) Validate() error {
	var errs []error
	if c.Workers < 1 {
		errs = append(errs, fmt.Errorf("workers must be >= 1, got %d", c.Workers))
	}
	if c.Buffer < 0 {
		errs = append(errs, fmt.Errorf("buffer must be >= 0, got %d", c.Buffer))
	}
	if c.BatchSize < 1 {
		errs = append(errs, fmt.Errorf("batch size must be >= 1, got %d", c.BatchSize))
	}
	if c.BatchWait < 0 || c.ParseDelay < 0 {
		errs = append(errs, errors.New("durations must not be negative"))
	}
	return errors.Join(errs...)
}

// Source produces raw lines. It has the same shape as a pipeline generator,
// so readers, synthetic data or a network feed are interchangeable.
type Source func(ctx context.Context, emit func(string) bool) error

// ReaderSource reads newline-delimited lines from r.
func ReaderSource(r io.Reader) Source {
	return func(ctx context.Context, emit func(string) bool) error {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			if !emit(sc.Text()) {
				return nil
			}
		}
		return sc.Err()
	}
}

// GeneratedSource emits n deterministic synthetic lines.
func GeneratedSource(n int, seed uint64) Source {
	return func(ctx context.Context, emit func(string) bool) error {
		g := accesslog.NewGenerator(seed, time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC))
		for range n {
			if !emit(g.Next()) {
				return nil
			}
		}
		return nil
	}
}

// Result is the outcome of a run.
type Result struct {
	Report  *accesslog.Report
	Stages  []pipeline.StageStats
	Elapsed time.Duration
}

// Run executes the pipeline until src is exhausted, a stage fails, or ctx is
// cancelled. On error the partial Result is still returned so callers can
// report how far processing got.
func Run(ctx context.Context, cfg Config, src Source) (Result, error) {
	if err := cfg.Validate(); err != nil {
		return Result{}, fmt.Errorf("invalid config: %w", err)
	}
	start := time.Now()
	p := pipeline.New(ctx)
	report := accesslog.NewReport()

	lines := pipeline.Generate(p, "read", src, pipeline.Buffer(cfg.Buffer))
	entries := pipeline.Map(p, "parse", lines, parser(cfg),
		pipeline.Workers(cfg.Workers), pipeline.Buffer(cfg.Buffer))
	kept := pipeline.Filter(p, "exclude", entries, func(e accesslog.Entry) bool {
		for _, prefix := range cfg.ExcludePrefixes {
			if strings.HasPrefix(e.Path, prefix) {
				return false
			}
		}
		return true
	}, pipeline.Buffer(cfg.Buffer))
	batches := pipeline.Batch(p, "batch", kept, cfg.BatchSize, cfg.BatchWait)
	pipeline.ForEach(p, "aggregate", batches, func(_ context.Context, b []accesslog.Entry) error {
		for _, e := range b {
			report.Add(e)
		}
		return nil
	})

	err := p.Wait()
	return Result{Report: report, Stages: p.Stats(), Elapsed: time.Since(start)}, err
}

// parser builds the parse stage function, applying the configured error
// policy: skip-and-count by default, fail-fast in strict mode.
func parser(cfg Config) pipeline.Func[string, accesslog.Entry] {
	return func(ctx context.Context, line string) (accesslog.Entry, error) {
		if cfg.ParseDelay > 0 {
			// Cancellation-aware simulated work: a sleeping worker must not
			// delay shutdown.
			select {
			case <-time.After(cfg.ParseDelay):
			case <-ctx.Done():
				// The pipeline is already cancelled, so this error cannot
				// become the recorded cause; it just stops the worker.
				return accesslog.Entry{}, ctx.Err()
			}
		}
		e, err := accesslog.Parse(line)
		if err != nil && !cfg.Strict {
			return e, pipeline.ErrSkip
		}
		return e, err
	}
}

// WriteStages prints the per-stage counters as a table.
func WriteStages(w io.Writer, stages []pipeline.StageStats) {
	fmt.Fprintf(w, "%-10s %8s %8s %8s\n", "stage", "in", "out", "dropped")
	for _, s := range stages {
		fmt.Fprintf(w, "%-10s %8d %8d %8d\n", s.Name, s.In, s.Out, s.Dropped)
	}
}
