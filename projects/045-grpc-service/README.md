# 045 · gRPC Service

A warehouse **inventory service** in **Go**, defined in Protocol Buffers and served
over gRPC. It uses all four RPC shapes (unary, server streaming, client streaming
and bidirectional streaming) and puts the cross-cutting parts of a production
service into **interceptors**: request ids, structured logging, panic recovery,
bearer-token auth and **deadline** enforcement.

```
$ client create KB-01 "Mechanical keyboard" 20
KB-01      Mechanical keyboard      qty=20    updated=2026-12-07T18:47:11Z
$ client adjust KB-01=10 MS-02=-50 NOPE=1          # client streaming
applied=1 rejected=2
  #1 MS-02: insufficient stock: MS-02 has 5, needs 50
  #2 NOPE: item not found: NOPE
$ client reserve KB-01=25 KB-01=10 MS-02=5          # bidirectional streaming
r1 ok, 5 left
r2 rejected: insufficient stock: KB-01 has 5, needs 10
r3 ok, 0 left
$ client -timeout 2s watch                          # server streaming, in another terminal
18:47:11  KB-01        +10 -> 30  (STOCK_EVENT_REASON_ADJUSTED)
18:47:11  KB-01        -25 -> 5  (STOCK_EVENT_REASON_RESERVED)
18:47:11  MS-02         -5 -> 0  (STOCK_EVENT_REASON_RESERVED)
$ client get NOPE
error: NotFound: item not found: NOPE
$ client -token wrong list
error: Unauthenticated: invalid bearer token
```

## The API

The contract is [`proto/inventory/v1/inventory.proto`](proto/inventory/v1/inventory.proto).

| RPC | Shape | What it shows |
|---|---|---|
| `CreateItem`, `GetItem` | unary | Domain errors mapped to status codes (`InvalidArgument`, `NotFound`, `AlreadyExists`) |
| `ListItems` | server streaming | One message per item, so memory stays flat however big the catalog gets |
| `WatchStock` | server streaming, long-lived | Pub/sub fan-out, cancellation, deadlines, and **backpressure** (slow watchers are cut off) |
| `BulkAdjust` | client streaming | Partial failure: bad lines are reported in the summary, not fatal to the stream |
| `Reserve` | bidirectional | Request/response correlation by `request_id` on one stream; send and receive run independently |

## Architecture

```mermaid
flowchart LR
    CLI[cmd/client] -- "unary + stream<br/>client interceptors:<br/>token, x-request-id" --> NET((HTTP/2))
    NET --> RID[request id] --> LOG[logging] --> REC[recovery] --> AUTH[auth] --> DL["deadline<br/>(unary only)"]
    DL --> SVC[internal/service<br/>proto ⇄ domain,<br/>error → status code]
    SVC --> STORE[internal/inventory<br/>Store + Subscriptions]
    NET --> HEALTH[grpc.health.v1]
```

```
proto/inventory/v1/   the contract (source of truth)
gen/inventory/v1/     protoc output, committed (do not edit)
internal/inventory/   domain: stock rules, events, subscriptions; no gRPC imports
internal/service/     transport: messages ⇄ domain types, errors ⇄ status codes
internal/interceptor/ middleware, each concern in its own file, unary + stream forms
internal/server/      wiring: interceptor chain, health, reflection, keepalive
internal/config/      INVENTORY_* environment variables, validated up front
cmd/server, cmd/client
```

## Concepts and design decisions

**Contract first, versioned package.** The `.proto` file is the API. The package
is `inventory.v1`. Adding fields (with new tag numbers) or RPCs stays in v1.
Renaming, renumbering or changing a field's type would break wire compatibility,
so that kind of change goes to `inventory.v2`, served next to v1. Enum zero values are
`*_UNSPECIFIED`, so an unset field cannot be mistaken for a real value.

**Domain kept apart from transport.** `internal/inventory` returns plain Go
errors (`ErrNotFound`, `ErrInsufficientStock`, …) and knows nothing about gRPC.
`internal/service` holds the only mapping to codes (`FailedPrecondition` for "not
enough stock" because retrying the same call won't help). Unknown errors become
`Internal` with a generic message, so internal error text never reaches clients.

**Interceptors are the gRPC middleware layer.** Each one has a single job and
comes in a unary and a stream form. Their order is deliberate:

| # | Interceptor | Why here |
|---|---|---|
| 1 | Request id | Reuses the caller's `x-request-id` or mints one, puts it in the context and the response header. Runs first so every later log line has it |
| 2 | Logging | One `slog` JSON line per call: method, code, duration, request id. Level depends on the code (client mistakes = INFO, auth = WARN, server faults = ERROR) |
| 3 | Recovery | A panicking handler returns `Internal` instead of killing the process; the stack is logged. It sits inside logging, so the logging layer sees the Internal code |
| 4 | Auth | `authorization: Bearer …`, constant-time compare, **fails closed** with no tokens configured. Health and reflection are public so load balancers and `grpcurl` work |
| 5 | Deadline | Unary only, see below |

**Deadlines everywhere.** gRPC carries the client's deadline to the server in the
`grpc-timeout` header and it becomes the handler's `ctx`. Every handler and stream loop checks
that context, so work stops when the client gives up. The server-side
`UnaryDeadline` interceptor adds the other half:
- a call **without** a deadline gets `INVENTORY_DEFAULT_TIMEOUT` (5s), so one
  careless client can't pin handlers forever;
- a deadline **longer** than `INVENTORY_MAX_TIMEOUT` (30s) is capped;
- a **tighter** client deadline is left alone.

*Trade-off:* streams are exempt. `WatchStock` is designed to stay open for hours, so
how long it lives is up to the client. Keepalive pings stop idle streams
from being dropped silently by NATs and proxies.

**Backpressure on `WatchStock`.** Every watcher has a bounded buffer
(`INVENTORY_WATCH_BUFFER`). Publishing never blocks: if a watcher's buffer is
full, that watcher is disconnected with `ResourceExhausted` ("resubscribe and
re-read current stock"). *Trade-off:* the alternative, blocking writers until the slowest
reader catches up, would let one stalled network client freeze every
stock change in the warehouse. Dropping a slow reader is cheap and
recoverable, and stalling every writer is not. Clients that need every event should use
a durable log (see extensions).

**Business failure vs. transport failure on streams.** In `BulkAdjust` and
`Reserve` a rejected line is data (`ok=false`, `failures[]`), not a stream error.
Ending the stream with an error would throw away the rest of a 10,000-line stock count
because of one typo. Only transport problems (cancel, deadline, auth) end a stream.

**Concurrency.** The store is a mutex-guarded map. Check-and-decrement happens under one
lock, so `Reserve` can never oversell. A test fires 500 concurrent reservations
at 100 units and runs under `-race`.

**Graceful shutdown.** On SIGTERM the server marks health `NOT_SERVING` (so load
balancers drain it), calls `GracefulStop` to let in-flight calls finish, and
force-stops after a 10s grace period, because long-lived watch streams would
otherwise hold shutdown open forever.

**Testing over an in-memory network.** The integration tests run the real
`server.New(...)` (whole interceptor chain, real HTTP/2 framing) over
`bufconn`, so no ports or sleeps are involved. Interceptors are also unit-tested in
isolation with fake streams, and the "stalled watcher" case uses a fake stream
whose `Send` blocks, so lagging is tested deterministically.

## Build, run, test

Requires Go 1.22+.

```bash
make test            # go test ./...
make race            # with the race detector
make build           # bin/server, bin/client

INVENTORY_TOKENS=dev-token ./bin/server                       # listens on :50051
INVENTORY_TOKEN=dev-token ./bin/client create KB-01 "Keyboard" 20
INVENTORY_TOKEN=dev-token ./bin/client -timeout 1m watch      # leave running
INVENTORY_TOKEN=dev-token ./bin/client reserve KB-01=3 KB-01=50
```

| Variable | Default | Meaning |
|---|---|---|
| `INVENTORY_ADDR` | `:50051` | listen address |
| `INVENTORY_TOKENS` | (required) | comma-separated accepted bearer tokens |
| `INVENTORY_DEFAULT_TIMEOUT` | `5s` | deadline for unary calls that arrive without one |
| `INVENTORY_MAX_TIMEOUT` | `30s` | cap on any unary deadline |
| `INVENTORY_WATCH_BUFFER` | `64` | queued events per watcher before it is dropped |

Config errors are collected and reported together at startup rather than one at a time.

With [grpcurl](https://github.com/fullstorydev/grpcurl) (reflection is enabled):

```bash
grpcurl -plaintext localhost:50051 list
grpcurl -plaintext -H 'authorization: Bearer dev-token' \
  -d '{"sku":"KB-01"}' localhost:50051 inventory.v1.InventoryService/GetItem
grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
```

### Regenerating code

Generated code in `gen/` is committed so that building needs only Go. After editing the
`.proto`, run `make tools` once (it installs `protoc-gen-go` v1.34.2 and
`protoc-gen-go-grpc` v1.5.1), then `make generate` (it needs `protoc` on `PATH`).

### Test results

49 tests across 5 packages pass, including under `-race` with `-count=3`:
domain rules and concurrency, subscription fan-out and lag handling, every
interceptor, config validation, and end-to-end runs of all six RPCs over
`bufconn` (status codes, auth, health without a token, expired deadlines, watch
streams ending at the client deadline).

## Possible extensions

- **TLS / mTLS** with `credentials.NewTLS`, moving the token into
  `PerRPCCredentials`. That type refuses to send credentials over plaintext,
  which is why this localhost demo uses a client interceptor instead.
- **Durable events**: back `WatchStock` with an event log and a `resume_from`
  sequence number, so a dropped watcher can catch up instead of re-reading.
- **Persistence**: swap the in-memory store for Postgres behind the same API,
  with `SELECT … FOR UPDATE` or a conditional `UPDATE … WHERE quantity >= $n`
  for reservations.
- **Rate limiting** interceptor (token bucket per caller) returning `ResourceExhausted`.
- **Client retries and hedging** with a service config (`retryPolicy` for
  `Unavailable` on idempotent `GetItem`).
- **OpenTelemetry** tracing via `otelgrpc` stats handlers; request id becomes trace id.
- **grpc-gateway** to expose the same proto as REST/JSON.
- **buf** for linting the proto and catching breaking changes in CI (`buf breaking`).
