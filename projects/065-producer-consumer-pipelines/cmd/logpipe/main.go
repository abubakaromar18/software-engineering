// Command logpipe summarises an access log using a concurrent
// producer-consumer pipeline. With no -input it processes synthetic data.
//
//	logpipe -lines 200000 -workers 8
//	logpipe -input testdata/sample.log -strict
//
// Ctrl-C cancels the pipeline cleanly and prints the partial report.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/065-producer-consumer-pipelines/internal/logpipe"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "logpipe:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	def := logpipe.DefaultConfig()
	fs := flag.NewFlagSet("logpipe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "log file to read (default: synthetic data)")
	lines := fs.Int("lines", 100_000, "synthetic lines to generate when -input is empty")
	seed := fs.Uint64("seed", 1, "seed for synthetic data")
	workers := fs.Int("workers", def.Workers, "parse workers (fan-out degree)")
	buffer := fs.Int("buffer", def.Buffer, "capacity of each inter-stage channel")
	batch := fs.Int("batch", def.BatchSize, "entries per aggregation batch")
	batchWait := fs.Duration("batch-wait", def.BatchWait, "max wait before flushing a partial batch")
	exclude := fs.String("exclude", strings.Join(def.ExcludePrefixes, ","), "comma-separated path prefixes to drop")
	delay := fs.Duration("parse-delay", 0, "simulated per-line work, e.g. 200us")
	timeout := fs.Duration("timeout", 0, "abort after this long (0 = no limit)")
	strict := fs.Bool("strict", false, "fail on the first malformed line")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg := logpipe.Config{
		Workers:    *workers,
		Buffer:     *buffer,
		BatchSize:  *batch,
		BatchWait:  *batchWait,
		ParseDelay: *delay,
		Strict:     *strict,
	}
	for _, p := range strings.Split(*exclude, ",") {
		if p = strings.TrimSpace(p); p != "" {
			cfg.ExcludePrefixes = append(cfg.ExcludePrefixes, p)
		}
	}

	src := logpipe.GeneratedSource(*lines, *seed)
	if *input != "" {
		f, err := os.Open(*input)
		if err != nil {
			return err
		}
		defer f.Close()
		src = logpipe.ReaderSource(f)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}

	res, err := logpipe.Run(ctx, cfg, src)
	if res.Report == nil { // config rejected before the pipeline started
		return err
	}
	if _, werr := res.Report.WriteTo(stdout); werr != nil {
		return werr
	}
	fmt.Fprintln(stdout)
	logpipe.WriteStages(stdout, res.Stages)
	fmt.Fprintf(stdout, "\nelapsed: %v (workers=%d)\n", res.Elapsed.Round(time.Millisecond), cfg.Workers)

	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		fmt.Fprintln(stderr, "logpipe: interrupted, report is partial:", err)
		return nil
	}
	return err
}
