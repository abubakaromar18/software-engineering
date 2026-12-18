# 056 · Optimistic Locking Inventory

**Stack:** TypeScript 5, Prisma 7 (driver-adapter runtime), SQLite via better-sqlite3, Vitest · **Level:** Starter · **Area:** Databases

A small inventory service that will not lose an update. Every `Product` row carries a
`version` column. Each write is a **compare-and-set**: it names the version it read, and the
`UPDATE` matches only if the row is still at that version. If someone else got there first,
the write changes nothing and the caller gets an `OptimisticLockError` saying which version
it expected and which one it found.

Two kinds of caller handle that conflict differently:

| Operation | Who holds the version | On conflict |
|---|---|---|
| `setQuantity(sku, qty, expectedVersion)`: an absolute value typed in after a stock-take | The client (a form field, or an HTTP `If-Match` / ETag) | **Report it.** A person chose the number from stale data, so they need to see the new state. |
| `reserve(sku, n)` / `receive(sku, n)`: a relative change | The service, read just before the write | **Retry.** "Take one mug" still makes sense after a refetch, so the service re-reads, re-checks stock and tries again with backoff. |

Every successful write also appends a `StockMovement` audit row in the **same transaction**,
so a rejected write leaves no trace, and the audit log has exactly one row per version.

## Concepts demonstrated

| Concept | Where |
|---|---|
| Optimistic concurrency control with a version column | `ProductRepository.applyVersioned` (`updateMany({ where: { sku, version } })`) |
| Telling "conflict" apart from "not found" after a zero-row update | the `count === 0` branch in `applyVersioned` |
| Conflict errors that carry what the client needs to recover | `OptimisticLockError { expectedVersion, actualVersion }` |
| Retry only what can safely be retried | `retryOnConflict` retries `OptimisticLockError` only; `InsufficientStockError` is a real answer |
| Exponential backoff with full jitter, injectable clock and RNG | `src/retry.ts` |
| Invariants re-checked on every attempt (no overselling) | `InventoryService.adjust` |
| Atomic write + audit log, and a schema constraint backing it | `$transaction` in `applyVersioned`, `@@unique([productId, version])` |
| An API with no unsafe path: there is no "update without version" method | `ProductRepository` |
| Config from the environment with validation | `src/config.ts` |
| Tests against a real database engine, with the real migrations | `test/helpers.ts`, `src/schema-bootstrap.ts` |
| A regression test for the bug itself (lost update without a version check) | `test/inventory-service.test.ts`, last `describe` |

## Architecture

```mermaid
flowchart LR
    Caller["Caller (demo / HTTP / CLI)"] --> Service[InventoryService<br/>validation, retry policy]
    Service -->|reserve / receive| Retry[retryOnConflict<br/>backoff + jitter]
    Retry --> Repo
    Service -->|setQuantity| Repo[ProductRepository<br/>compare-and-set + audit]
    Repo --> Prisma[PrismaClient<br/>+ better-sqlite3 adapter]
    Prisma --> DB[(SQLite<br/>Product, StockMovement)]
```

What happens when two writers race:

```
 writer A                         database (version)            writer B
 read  qty=15 v=0  ─────────────▶ 0 ◀───────────── read  qty=15 v=0
 UPDATE … WHERE version=0         1  (A wins, count=1)
 INSERT movement v=1                                  UPDATE … WHERE version=0
                                  1  (count=0)        → OptimisticLockError(0, 1)
                                                      retry: read qty=14 v=1
                                  2  (count=1)        UPDATE … WHERE version=1 ✓
```

## Design decisions and trade-offs

- **Optimistic, not pessimistic.** No row locks are held while the application thinks, so
  reads never block and a slow client can't stall others. The price is wasted work under heavy
  contention on one row: in the demo, 20 orders for one SKU cost about 19 retries. For a few
  very hot rows, `SELECT … FOR UPDATE` or an atomic `UPDATE … SET quantity = quantity - 1
  WHERE quantity >= 1` would be cheaper. The version column is the general tool. It works for
  any field, including edits a person makes over several minutes in a form.
- **`updateMany` instead of `update`.** Prisma's `update` needs a unique `where`, and it
  throws `P2025` when nothing matches, which hides why. `updateMany` returns a count, and the
  follow-up read turns that count into one of two precise errors.
- **An integer version rather than `updatedAt`.** Timestamps can collide within one clock tick
  and can drift between servers. A counter is exact, and it doubles as the audit sequence number.
- **The retry policy lives in the service, not the repository.** Whether a conflict can be
  retried depends on what the change means (absolute vs relative), which is business knowledge.
- **SQLite for the runnable project.** SQLite runs one writer at a time, but the race this
  project guards against happens in the application: two async callers read the same version
  before either one writes. That happens here exactly as it would on Postgres, and the tests
  prove it. To move to Postgres, change the datasource provider and use `@prisma/adapter-pg`.
  The repository code stays the same.

## Build, run, test

Requires Node.js ≥ 20.19.

```bash
npm install
npm test          # runs `prisma generate`, then 28 Vitest tests
npm run typecheck
npm run demo      # builds and runs the walkthrough below
```

To use a persistent database instead of the throwaway ones the tests and demo create:

```bash
export DATABASE_URL="file:./inventory.db"
npm run migrate   # prisma migrate deploy
```

Configuration (all optional): `DATABASE_URL`, `RETRY_MAX_ATTEMPTS` (default 5),
`RETRY_BASE_DELAY_MS` (5), `RETRY_MAX_DELAY_MS` (100).

**About the migration.** `prisma/migrations/20261218000000_init/migration.sql` is in the
standard Prisma Migrate format. It was written by hand because the environment this project
was built in could not download Prisma's native schema-engine binary. Prisma 7's client
needs no native engine, and `prisma generate` worked there with
`PRISMA_SCHEMA_ENGINE_BINARY=/bin/true` set. With normal network access, `prisma migrate dev`
and `migrate deploy` work as usual. Tests and the demo apply the same SQL files through
`applyMigrations`, so the migration itself is covered by the tests.

## Example output

```
== 1. Two clerks, one version ==
Alice and Bob both read quantity=10 at version 0
Alice saves 8          -> ok, now version 1
Bob saves 12           -> rejected: Product KB-01 was modified concurrently: expected version 0, found 1

== 2. Twenty concurrent orders for twelve mugs ==
sold=12 outOfStock=8 retries=19
final quantity=0 version=12 auditRows=12
```

## Tests

- `product-repository.test.ts`: version bump on success; stale and future versions rejected
  with both version numbers; the losing write leaves the row and the audit log untouched;
  not-found is told apart from a conflict; exactly one of two same-version writers wins;
  the unique `(productId, version)` constraint holds.
- `inventory-service.test.ts`: input validation; a client-held version conflict is reported,
  not retried; 25 concurrent orders against 15 units sell exactly 15; the audit rows add up to
  the final quantity; stock is re-checked on each retry; a conflict is raised once retries run
  out; and a naive read-modify-write without a version **does** lose updates.
- `retry.test.ts`: retries only on conflicts, respects `maxAttempts`, and its backoff ceilings
  (10 → 20 → 40 → capped 50) are checked with a fixed random number generator.
- `config.test.ts`: defaults, overrides and rejection of malformed values.

## Possible extensions

- A small HTTP layer that sends `ETag: "<version>"`, requires `If-Match` on `PUT`, and maps
  `OptimisticLockError` to `409`/`412`.
- A Prisma client extension that adds the version check and increment to every model automatically.
- Postgres with docker-compose, comparing contention costs against `SELECT … FOR UPDATE` and
  an atomic conditional decrement.
- Reservations that expire (hold stock for 15 minutes) on top of the same compare-and-set.
- Retry metrics: a histogram of attempts per operation, to spot hot SKUs.
