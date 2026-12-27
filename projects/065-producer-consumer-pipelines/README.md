# 065 · Producer-Consumer Pipelines (Go)

A small, generic **pipeline library** for Go (`pipeline/`) and a concrete
application built on it (`cmd/logpipe`): an access-log summariser that reads
lines, parses them on a worker pool, filters, batches and aggregates, with
**bounded channels** between every stage and **one context** that stops the
whole graph on the first error, on Ctrl-C, or on a timeout.

Standard library only. No external dependencies.

## What it shows

| Concept | Where |
|---|---|
| **Pipeline as a goroutine group.** `Pipeline` owns every stage goroutine, like `errgroup`: the first error (or panic) cancels a shared `context.WithCancelCause`, and `Wait` returns that first cause. Stages never decide who wins; the context does. | `pipeline/pipeline.go` |
| **Bounded channels = backpressure.** Every stage's output channel has a fixed capacity (`Buffer(n)`). A slow consumer fills it, which blocks the producer, so memory stays bounded however large the input is. A test asserts the producer never runs more than the sum of buffers ahead of the sink. | `send()`, `TestBoundedChannelsApplyBackpressure` |
| **Cancellation everywhere.** Every blocking send and receive goes through `send`/`recv`, which also select on `ctx.Done()`. That one rule is what makes shutdown prompt and leak-free; every test checks for leaked goroutines. | `pipeline/pipeline.go`, `assertNoLeaks` |
| **Fan-out / fan-in.** `Map(..., Workers(n))` runs n workers on one input channel (fan-out) and a closer goroutine closes the shared output after the last worker finishes (fan-in). `Merge` fans in independent channels. | `pipeline/stages.go` |
| **Order preservation with bounded memory.** `OrderedMap` tags items with sequence numbers, processes them in parallel and re-sequences them. A counting semaphore caps in-flight items at `2×workers`, so one slow item stalls the stage instead of growing the reorder buffer forever. | `OrderedMap`, `TestOrderedMapBoundsInFlightItems` |
| **Key-affine partitioning.** `Partition` routes items by key hash so all events for one key go to the same sequential consumer, in order. A shared worker pool cannot guarantee that. | `Partition`, `TestPartitionKeepsPerKeyOrder` |
| **Size-or-time batching.** `Batch` flushes when full *or* when the oldest item has waited `maxWait`, bounding latency at low load while amortising work at high load. | `Batch` |
| **Explicit error policy.** Stage functions return `ErrSkip` to drop an item (counted) or any other error to fail fast. The app maps this to a `-strict` flag. Panics become `*PanicError` with a stack trace instead of crashing the process. | `ErrSkip`, `PanicError`, `logpipe.parser` |
| **Observability.** Per-stage `In/Out/Dropped` atomic counters, readable while running. | `pipeline/stats.go` |
| **Separation of concerns.** Pure domain logic (`internal/accesslog`, with no goroutines) is separate from the concurrency (`pipeline`) and from the wiring (`internal/logpipe`). `main` only parses flags and signals. Each layer is tested on its own. | package layout |

## Architecture

```mermaid
flowchart LR
  src["read<br/>(Generate)"] -->|"chan string<br/>cap=buffer"| parse
  subgraph parse["parse · Map × N workers"]
    w1[worker 1]
    w2[worker 2]
    wn[worker N]
  end
  parse -->|"chan Entry<br/>cap=buffer"| ex["exclude<br/>(Filter)"]
  ex -->|"chan Entry"| b["batch<br/>size / maxWait"]
  b -->|"chan []Entry"| agg["aggregate<br/>(ForEach, single goroutine)"]
  ctx(("shared ctx<br/>cancel on first error")) -.-> src & parse & ex & b & agg
```

```
pipeline/            generic library: Pipeline, Generate/FromSlice, Map, Filter,
                     OrderedMap, Batch, Merge, Partition, ForEach, Collect
internal/accesslog/  log format parser, report aggregation, synthetic generator
internal/logpipe/    application wiring + Config validation (tested end to end)
cmd/logpipe/         CLI: flags, signals, timeout, output
testdata/sample.log  small hand-written input with one malformed line
```

### Design decisions and trade-offs

- **Stages are generic functions, not methods.** Go methods cannot have type
  parameters, so `Map[In, Out](p, ...)` takes the pipeline as an argument. The
  upside is that stages compose as ordinary calls and the types flow through.
- **Stage names are required and unique.** They appear in errors
  (`stage "parse": malformed log line`) and stats. A duplicate panics at
  construction time, because it is a programming error, not a runtime one.
- **Unordered by default.** `Map` with workers gives maximum throughput;
  `OrderedMap` costs a dispatcher, a re-sequencer and a window that a slow
  head item can stall (head-of-line blocking). Callers choose.
- **Single-goroutine sink instead of a locked aggregate.** The report is only
  touched by `ForEach`, so `Report` needs no mutex. Batching keeps that one
  goroutine from becoming a per-item bottleneck.
- **Exact percentiles.** `Report` keeps every latency and sorts on demand.
  That is fine for millions of lines but O(n) memory. A streaming sketch
  (t-digest, HDR histogram) would trade a little accuracy for constant memory.
- **Results on error are partial, not discarded.** `Collect` and `logpipe.Run`
  return what was processed so far alongside the error, so an interrupted run
  still prints a useful report.

## Build, run, test

Requires Go 1.23+.

```sh
make test     # go test ./...
make race     # go test -race ./...   (all tests also check for goroutine leaks)
make bench    # worker-count benchmark for Map
make demo     # same workload with 1 and 8 workers
make build && ./bin/logpipe -help
```

### Example

```console
$ ./bin/logpipe -input testdata/sample.log
requests: 8
window:   2026-12-27T09:00:00Z .. 2026-12-27T09:00:07Z
status:   2xx=5 3xx=1 4xx=1 5xx=1
latency:  p50=15ms p95=310ms p99=310ms
top paths:
       2  /api/orders
       2  /api/users
       1  /
       1  /api/cart
       1  /api/orders/42

stage            in      out  dropped
read              0       10        0
parse            10        9        1     <- malformed line skipped
exclude           9        8        1     <- /healthz dropped
batch             8        1        0
aggregate         1        1        0

$ ./bin/logpipe -input testdata/sample.log -strict
logpipe: stage "parse": malformed log line: want 5 fields, got 7
```

Fan-out speed-up with simulated 1 ms of work per line (5,000 synthetic lines):

```console
$ ./bin/logpipe -lines 5000 -workers 1 -parse-delay 1ms | tail -1
elapsed: 5.737s (workers=1)
$ ./bin/logpipe -lines 5000 -workers 8 -parse-delay 1ms | tail -1
elapsed: 729ms (workers=8)
```

Cancellation: a timeout (or Ctrl-C) stops every stage within milliseconds and
prints the partial report:

```console
$ ./bin/logpipe -lines 1000000 -parse-delay 100us -timeout 300ms | tail -7
stage            in      out  dropped
read              0     1292        0
parse          1228     1201       24
...
elapsed: 301ms (workers=4)
logpipe: interrupted, report is partial: context deadline exceeded
```

Benchmark (`make bench`, 256 items × 50 µs simulated I/O):

```
BenchmarkMapWorkers/workers=1     239.8 ms/op
BenchmarkMapWorkers/workers=4      50.0 ms/op
BenchmarkMapWorkers/workers=16     12.8 ms/op
```

## Using the library

```go
p := pipeline.New(ctx)
urls := pipeline.FromSlice(p, "urls", list)
pages := pipeline.OrderedMap(p, "fetch", urls, fetch, pipeline.Workers(8), pipeline.Buffer(16))
ok := pipeline.Filter(p, "non-empty", pages, func(pg Page) bool { return len(pg.Body) > 0 })
pipeline.ForEach(p, "store", pipeline.Batch(p, "batch", ok, 100, time.Second), saveBatch)
if err := p.Wait(); err != nil { ... }
```

## Possible extensions

- Per-item retry with exponential backoff as a stage decorator.
- Rate-limited stages (a token bucket in front of `Map`).
- Dynamic worker scaling from queue depth (`len(ch)` / `cap(ch)` as a signal).
- Dead-letter output: send failed items to a side channel instead of dropping them.
- Export `Stats` as Prometheus metrics, or add per-stage latency histograms.
- Streaming percentile sketch to make `Report` constant-memory.
