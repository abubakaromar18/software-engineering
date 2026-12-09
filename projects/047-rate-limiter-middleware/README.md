# 047 · Rate Limiter Middleware

Four rate-limiting algorithms in **Go** behind one interface, and `net/http`
middleware that puts any of them in front of an API. Clients over budget get
`429 Too Many Requests` with a `Retry-After` header, every response
advertises the remaining budget in `RateLimit-*` headers, and the leaky
bucket can **shape** traffic by delaying requests rather than reject them.
Standard library only, no dependencies.

```
$ ratelimitd -limit 1 -period 2s -burst 3          # token bucket: burst of 3, then 1 every 2s
# (Go canonicalises header names to "Ratelimit-*"; HTTP header names are case-insensitive)
$ for i in 1 2 3 4 5; do curl -s -o /dev/null -w "%{http_code}  " -D - localhost:8080/api/time | grep -i 'remaining\|retry'; done
200  Ratelimit-Remaining: 2
200  Ratelimit-Remaining: 1
200  Ratelimit-Remaining: 0
429  Ratelimit-Remaining: 0  Retry-After: 2
429  Ratelimit-Remaining: 0  Retry-After: 2
$ curl -s localhost:8080/api/time
{"error":"rate_limited","message":"too many requests; retry after the indicated delay","retry_after_seconds":2}

$ ratelimitd -algorithm leaky-bucket -limit 5 -period 1s -burst 3    # 4 requests fired at once
200 after 0.0006s      # served immediately
200 after 0.1969s      # held 200ms: requests leave the bucket evenly spaced
200 after 0.3956s      # held 400ms
429 after 0.0003s      # queue of 3 full: overflow is rejected
```

## The algorithms

| Algorithm | State per key | Bursts | Exact? | Behaviour when over budget |
|---|---|---|---|---|
| **Token bucket** (`token-bucket`) | 2 numbers | Up to `burst` at once, then `rate` | Yes | Reject |
| **Leaky bucket** (`leaky-bucket`) | 1 timestamp | None: output is smoothed to `rate` | Yes | Delay up to `capacity` slots, then reject |
| **Sliding window log** (`sliding-log`) | `limit` timestamps | Up to `limit` per any window | Yes | Reject |
| **Sliding window counter** (`sliding-counter`) | 2 counters + 1 timestamp | Up to `limit` per window (approx.) | Approximate | Reject |

**Token bucket.** A bucket of `burst` tokens refills at `rate`; each request
spends one. There is no background goroutine dripping tokens in: refill is
computed lazily from the time since the last request, so an idle key costs
nothing. Best default for APIs because it forgives short bursts.

**Leaky bucket (as a queue).** Requests pour into a bucket of `capacity`
slots that drains at exactly `rate`. The queue is *virtual*: like the Generic
Cell Rate Algorithm, it stores only the next free departure time. A request
arriving now would depart at `max(now, nextFree)`; if that is more than
`capacity-1` intervals away it overflows. Admitted requests carry a `Delay`
that the middleware honours, which is **traffic shaping** (smooth the output)
as opposed to the others' **policing** (drop the excess). `capacity 1`
degenerates to pure policing at `rate`.

**Sliding window log.** Keeps a ring buffer of the last `limit` admission
times and admits only if fewer than `limit` fall in `(now-period, now]`. It is
exact, with no "double burst at the window boundary" (tested), but costs
O(limit) memory per key.

**Sliding window counter.** Two fixed-window counters, with the previous
window weighted by how much of it still overlaps the sliding window:
`estimate = prev × (1 − elapsed/period) + curr`. O(1) memory; the trade-off is
that it assumes the previous window's requests were evenly spread. If they
were all at its very end the estimate under-counts, and in the worst case up
to about `2 × limit` requests fit in one true sliding window (the property
test encodes that bound).

`Retry-After` is not a guess. Each algorithm solves for the exact moment the
next request would fit (for the counter, by solving the weighted estimate for
time), rounds *up*, and a shared test checks that a client waiting exactly
`RetryAfter` is admitted.

## Architecture

```mermaid
flowchart LR
  req[HTTP request] --> mw[middleware]
  mw -->|Exempt?| next[next handler]
  mw -->|KeyFunc: IP / X-Forwarded-For / API key| key[(key)]
  key --> L{{limiter.Limiter}}
  L --> TB[TokenBucket]
  L --> LB[LeakyBucket]
  L --> SWL[SlidingWindowLog]
  L --> SWC[SlidingWindowCounter]
  TB & LB & SWL & SWC --> store["store[S]: 32 sharded maps<br/>+ idle-key eviction"]
  L -->|Decision| mw
  mw -->|denied| r429[429 + Retry-After + JSON]
  mw -->|Delay > 0| wait[wait, abort on ctx cancel] --> next
  mw -->|allowed| next
```

```
limiter/
  limiter.go        Decision, Limiter interface, Rate, options, validation
  clock.go          Clock interface; FakeClock for deterministic tests
  store.go          generic sharded per-key state with amortised eviction
  tokenbucket.go    \
  leakybucket.go     >  each algorithm = one pure "update state -> Decision" func
  slidingwindow.go  /
  factory.go        Config -> Limiter (what the binary's flags map to)
middleware/
  middleware.go     http.Handler wrapper, headers, 429 body, shaping
  keys.go           KeyFunc: ByClientIP(trustProxy), ByHeader(name)
cmd/ratelimitd/     demo API: flags/env config, graceful shutdown
```

## Software engineering concepts

- **Strategy pattern behind a small interface.** `Limiter` has one method
  returning a rich `Decision`. The middleware never knows which algorithm it
  is talking to; swapping is a config change.
- **Separation of mechanism and policy.** The generic `store[S]` owns
  locking, lookup and eviction once. Each algorithm only supplies the state
  type and a function that updates it, so the four implementations contain no
  concurrency code at all.
- **Dependency injection of time.** A `Clock` interface with a `FakeClock`
  makes every test deterministic and instant. Nothing in the test suite
  sleeps except one 1ms check of the real timer.
- **Lock sharding.** Keys hash (FNV-1a) to one of 32 independently locked
  shards, so unrelated clients do not contend. The hot-key benchmark shows
  the remaining worst case: one key is serialised on one lock, by design,
  because its state must be updated atomically.
- **Bounded memory.** Keys are often client IPs, an unbounded set. Idle keys
  are evicted during a sweep that runs at most once per TTL per shard, which
  amortises the O(n) scan. The constructor **refuses a TTL shorter than the
  key's recovery time**, because evicting a key early silently hands that
  client a fresh budget.
- **Fail-safe defaults.** `ByClientIP` uses the TCP peer address unless you
  opt into `X-Forwarded-For`, since trusting that header from the open
  internet lets any client dodge the limit (tested). `MaxDelay` stops a long
  shaping queue from pinning handler goroutines, and a client that
  disconnects while queued is dropped via its request context.
- **Validated configuration with typed errors.** All config errors wrap
  `ErrInvalidConfig`, so callers can use `errors.Is`.
- **Property-style tests.** Beyond per-algorithm examples, shared tests run
  every algorithm through the same invariants: keys are independent,
  `RetryAfter` is honest, no 1-second window ever exceeds the algorithm's
  theoretical bound under a 100 req/s hammer, and 32 goroutines racing on
  one key admit *exactly* the budget (run under `-race`).

### Trade-offs and decisions

- **In-process state.** Limits are per instance. Three replicas behind a
  load balancer give each client three budgets. The fix is a shared store
  (Redis with a Lua script or `INCR`/`EXPIRE`), noted below. Keeping it
  in-process keeps the core algorithms readable and testable.
- **`float64` tokens.** Fractional tokens make refill exact for any rate
  without accumulating integer rounding drift. Float noise is absorbed when
  converting to `time.Duration`.
- **Over-rejection at `MaxDelay`.** When a shaped request would wait too
  long, the middleware rejects it, but the leaky bucket already reserved its
  slot. Erring toward rejecting is the safe direction; a cancel/refund API
  would fix it at the cost of a wider interface.
- **Integer-second headers.** HTTP carries whole seconds, so sub-second
  waits are rounded *up* to 1: clients never retry too early.

## Build, run, test

Requires Go 1.22+.

```bash
make test       # go test ./...
make race       # with the race detector
make bench      # benchmarks for every algorithm
make run        # demo server on :8080 (token bucket, burst 3, 1 per 2s)

go run ./cmd/ratelimitd -algorithm sliding-counter -limit 100 -period 1m
go run ./cmd/ratelimitd -key-header X-API-Key     # limit per API key instead of per IP
```

Every flag also reads a `RATELIMIT_*` environment variable as its default
(`RATELIMIT_ALGORITHM`, `RATELIMIT_LIMIT`, `RATELIMIT_PERIOD`,
`RATELIMIT_BURST`, `RATELIMIT_KEY_HEADER`, `RATELIMIT_ADDR`). `/healthz` is
exempt from limiting.

Using the middleware in your own service:

```go
lim, err := limiter.NewTokenBucket(limiter.Rate{Limit: 100, Period: time.Minute}, 20)
if err != nil { log.Fatal(err) }
mw, err := middleware.New(middleware.Options{Limiter: lim, Key: middleware.ByHeader("X-API-Key")})
if err != nil { log.Fatal(err) }
http.ListenAndServe(":8080", mw(apiHandler))
```

### Benchmarks

One decision on a 2-vCPU cloud container (`go test -bench . -benchmem ./limiter`):

| Benchmark | token-bucket | leaky-bucket | sliding-log | sliding-counter |
|---|---|---|---|---|
| single key | 123 ns | 95 ns | 107 ns | 129 ns |
| parallel, 4096 keys | 110 ns | 103 ns | 198 ns | 123 ns |
| parallel, one hot key | 125 ns | 101 ns | 124 ns | 233 ns |

All paths are 0 allocs/op once a key exists. The sliding log's higher
many-keys cost is the price of allocating a `limit`-sized ring the first time
each key appears.

## Possible extensions

- A Redis-backed store so limits hold across replicas (atomic Lua script per
  algorithm), with the in-memory store as a local fallback.
- Per-route or per-plan limits (`Options.Limiter` chosen by a resolver func).
- Prometheus counters for allowed/rejected/delayed decisions per route.
- A cancel/refund method so reserved leaky-bucket slots can be returned.
- Cost-based limiting (`AllowN(key, n)`) for expensive endpoints.
