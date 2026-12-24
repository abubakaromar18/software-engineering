# 062 · Modular Monolith (Go)

One deployable, four business modules, enforced boundaries. A small shop
backend (catalog → inventory → ordering → notifications) built as a **modular
monolith**: a single binary and process, but with modules that are as
decoupled as microservices *in code*, and with automated checks that stop
those boundaries from eroding.

Standard library only. No external dependencies.

## What it shows

| Concept | Where |
|---|---|
| **Module = public package + private internals.** Each module exposes one package (`modules/<name>`) with DTOs, sentinel errors and a `Module` type; its model and storage live in `modules/<name>/internal/...`, which **the Go compiler forbids** other modules from importing. | `modules/*` |
| **Dependency direction as data.** An allowlist (`internal/app/architecture.go`) says which module may import which. A fitness-function test parses every import and fails on violations, private-package reach-ins, imports of the composition root, and cycles. | `internal/archcheck`, `internal/app/architecture_test.go` |
| **Consumer-defined ports.** Ordering declares the two-method `ProductLookup` and `StockReserver` interfaces it needs rather than depending on whole module types, so it is unit-tested with five-line fakes. | `modules/ordering/ordering.go` |
| **Synchronous calls for queries/commands, events for reactions.** Ordering *calls* catalog and inventory because it needs their answer; it *publishes* `OrderPlaced` / `OrderCancelled` because it doesn't care who reacts. Notifications subscribes, so ordering has no idea notifications exists. | `internal/platform/eventbus`, `modules/notifications` |
| **Error contracts at the boundary.** Private domain errors are wrapped in each module's public sentinels (`catalog.ErrNotFound`, `inventory.ErrInsufficientStock`, ...), so callers match with `errors.Is` without importing private packages. HTTP adapters map them to status codes. | `translate()` in each module |
| **Composition root.** `internal/app` is the only package that knows every module; it wires dependencies and mounts each module's routes on one mux. | `internal/app/app.go` |
| **Atomic multi-line reservations** under one lock, with a race test proving no overselling. | `modules/inventory/internal/stock` |
| **Outbox-style audit** of notification attempts; a failing provider is recorded and reported but never rolls back the order. | `modules/notifications/internal/outbox` |
| 12-factor config, structured logging (`log/slog`), graceful shutdown, panic recovery. | `internal/config`, `cmd/server` |

## Architecture

```mermaid
flowchart LR
  subgraph process["one process / one binary"]
    app["internal/app<br/>(composition root)"]
    subgraph modules
      catalog
      inventory
      ordering
      notifications
    end
    bus(["eventbus"])
  end
  app --> catalog & inventory & ordering & notifications
  ordering -- "Product()" --> catalog
  ordering -- "Reserve()/Release()" --> inventory
  ordering -- "publish OrderPlaced / OrderCancelled" --> bus
  bus -- "subscribe" --> notifications
```

The module graph above is generated, not hand-maintained: `make arch` prints
the *observed* graph from source:

```text
flowchart LR
  notifications --> ordering
  ordering --> catalog
  ordering --> inventory
archlint: 18 imports checked, boundaries OK
```

Layout:

```
cmd/server          HTTP server (main)
cmd/archlint        boundary checker CLI (pre-commit / CI)
internal/app        composition root + Architecture rules + e2e tests
internal/archcheck  import parser, rule engine, cycle detection, Mermaid
internal/config     env config
internal/platform   shared kernel: eventbus, httpx JSON helpers
modules/catalog     products & prices          (depends on nothing)
modules/inventory   stock & reservations       (depends on nothing)
modules/ordering    order lifecycle            (catalog, inventory)
modules/notifications reacts to order events   (ordering)
```

### Two layers of enforcement

1. **Compiler** — `modules/ordering/internal/order` cannot be imported from
   `modules/inventory`; the build fails with `use of internal package ... not allowed`.
2. **Architecture test** — public packages *can* import each other, so
   `inventory` importing `catalog` compiles but fails `go test`:

   ```text
   violation: modules/inventory/zz_bad.go: imports "modules/catalog": dependency inventory -> catalog is not allowed
   archlint: 1 violation(s)
   ```

## Design decisions and trade-offs

- **Monolith first.** One deploy, in-process calls, no network failure modes,
  trivially consistent tests. The price: modules share a process, so a memory
  leak in one hurts all, and they scale together. Because boundaries are
  already clean, extracting a module later means replacing a port
  implementation with an HTTP/gRPC client and the bus with a broker.
- **Synchronous event bus.** Deterministic and easy to test; subscriber errors
  and panics are isolated and logged. Trade-off: a slow subscriber slows the
  publisher, and events are lost on crash. A production version would persist
  events in a transactional outbox and dispatch asynchronously.
- **Each module owns its data.** Separate in-memory stores per module; no
  module reads another's tables. With a database, this becomes one schema per
  module rather than shared tables.
- **Parsing imports instead of type-checking.** `go/parser` with
  `ImportsOnly` is fast, dependency-free and good enough for boundary rules.
  It cannot catch coupling via reflection or shared global state.
- **Prices are copied into orders** at placement, so catalog changes never
  rewrite history. Inventory does not validate SKUs against the catalog, which
  keeps it independent; ordering only reserves SKUs the catalog knows.
- **Reserve before save.** A stored order always has stock held. If a later
  step could fail (e.g. a real DB write), a compensating `Release` would be
  needed; with in-memory storage that step cannot fail.

## Build, run, test

Requires Go 1.22+ (uses method-and-path `ServeMux` patterns).

```bash
make test       # go test -race ./...   (unit, module, e2e and architecture tests)
make arch       # print module graph, fail on boundary violations
make run        # SEED=true go run ./cmd/server  -> :8080
make vet        # go vet + gofmt check
```

Configuration (environment):

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `:8080` | listen address |
| `SEED` | `false` | load demo products and stock |
| `LOG_LEVEL` | `info` | `debug` logs every request |
| `SHUTDOWN_TIMEOUT` | `10s` | graceful shutdown window |

## Example session

```bash
$ curl -s -XPOST localhost:8080/orders \
    -d '{"customer":"ada","lines":[{"sku":"BOOK-GO","qty":2},{"sku":"PEN-01","qty":4}]}'
{"id":"ord-000001","customer":"ada","status":"placed","lines":[{"sku":"BOOK-GO","qty":2,"unit_price_cents":3999},{"sku":"PEN-01","qty":4,"unit_price_cents":150}],"total_cents":8598,"placed_at":"2026-12-24T18:44:21.130473718Z"}

$ curl -s localhost:8080/inventory/BOOK-GO
{"sku":"BOOK-GO","available":1}

$ curl -s -XPOST localhost:8080/orders -d '{"customer":"bob","lines":[{"sku":"BOOK-GO","qty":2}]}'   # 409
{"error":"ordering: out of stock: inventory: insufficient stock: insufficient stock: BOOK-GO has 1, need 2"}

$ curl -s localhost:8080/notifications
[{"seq":1,"recipient":"ada","subject":"Order ord-000001 confirmed","status":"sent","at":"2026-12-24T18:44:21.130490553Z"}]
```

Endpoints: `GET/POST /catalog/products`, `GET /catalog/products/{sku}`,
`GET /inventory/{sku}`, `POST /inventory/{sku}/restock`, `GET/POST /orders`,
`GET /orders/{id}`, `POST /orders/{id}/cancel`, `GET /notifications`, `GET /healthz`.

## Possible extensions

- Persist each module in its own Postgres schema and add a transactional outbox
  with an async dispatcher (and idempotent subscribers).
- Extract `notifications` into a separate service by swapping the in-process
  bus for NATS/Kafka, with no change to ordering.
- Add a payment module with a saga coordinating reserve → charge → confirm.
- Extend `archcheck` with layer rules inside a module (e.g. `domain` may not
  import `http`) and run `archlint` as a pre-commit hook.
