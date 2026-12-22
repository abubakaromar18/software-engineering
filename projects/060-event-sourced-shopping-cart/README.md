# Event-Sourced Shopping Cart

A shopping cart in Kotlin where **the event log is the database**. No table holds "the cart". Every
change is stored as an immutable event (`ItemAdded`, `CouponApplied`, `CartCheckedOut` and so on).
The current state is a left fold over those events. Read models are projections that can be thrown
away and rebuilt from the log whenever you like.

There are no framework dependencies. The project has:

- a small generic **event-sourcing kernel**: aggregate, event store contract, repository, snapshots
  and projections;
- a **cart aggregate** written as two pure functions, `decide` and `evolve`;
- two **event stores**: an in-memory one, and a durable append-only file with CRC checksums and
  atomic multi-event batches that survive crashes;
- **snapshots** that cap the replay cost, stored atomically and treated as a disposable cache;
- **schema evolution** through upcasters, so old events are upgraded as they are read;
- three **rebuildable projections**: cart list, per-SKU funnel, and a sales report;
- a CLI and a scripted demo.

## Example

```text
$ cart demo
# 1. Commands become events
v1   #1    2026-12-01T09:00:00Z  CartOpened customer=alice
v2   #2    2026-12-01T09:07:00Z  ItemAdded MUG-001 x2 @ $12.50
v3   #3    2026-12-01T09:14:00Z  ItemAdded TEE-002 x1 @ $24.00
v4   #4    2026-12-01T09:21:00Z  ItemAdded PEN-004 x3 @ $4.99
v5   #5    2026-12-01T09:28:00Z  ItemQuantityChanged PEN-004 -> 1
v6   #6    2026-12-01T09:35:00Z  CouponApplied WELCOME10 (-10%)

# 2. Loading uses the latest snapshot plus the tail of the stream
cart alice-1  [OPEN]  customer=alice  version=6
loaded from: snapshot@v4 + 2 event(s)
  MUG-001  Ceramic mug            2 x   $12.50 =    $25.00
  TEE-002  Logo t-shirt           1 x   $24.00 =    $24.00
  PEN-004  Gel pen 3-pack         1 x    $4.99 =     $4.99
  subtotal                                      $53.99
  coupon WELCOME10 (-10%)                       -$5.40
  total                                         $48.59

# 3. Business rules are enforced by the aggregate
rejected: MUG-001 would exceed 99 units

# 4. Projections are built from the global log
== carts ==
  alice-1      alice      CHECKED_OUT  items=4
  bob-1        bob        CHECKED_OUT  items=3
  cara-1       cara       ABANDONED    items=2
== sales ==
  opened=3 checked-out=2 abandoned=1 with-coupon=1
  revenue=$109.09 avg-order=$54.54 conversion=66.7%
  2026-12-01  orders=2  revenue=$109.09
== top sellers ==
  MUG-001  purchased=3   added=3   removed=0
  TEE-002  purchased=3   added=3   removed=0
  PEN-004  purchased=1   added=5   removed=2

# 5. Rebuilding every projection from position 0 gives the same answer
rebuild matches: yes
```

A session on disk persists between invocations. The default is a snapshot every 5 events:

```text
$ cart open web-1 alice && cart add web-1 MUG-001 2 && cart add web-1 PEN-004
$ cart coupon web-1 holiday25
v4  CouponApplied HOLIDAY25 (-25%)
total $22.49
$ cart checkout web-1
v5  CartCheckedOut total=$22.49
total $22.49  (snapshot saved at v5)
$ cart checkout web-1
rejected: cart is already checked out          # exit code 1
$ head -2 cart-data/events.log      # tab-separated
72465e1a  1  cart-web-1  1  2026-12-22T18:48:29.079615480Z  1  CartOpened@1?customerId=alice
254f0de4  2  cart-web-1  2  2026-12-22T18:48:29.219924349Z  1  ItemAdded@2?sku=MUG-001&quantity=2&unitPriceCents=1250
```

## Architecture

```mermaid
flowchart LR
    CLI[cli.Cli] --> SVC[app.CartService]
    SVC -- "price / coupon lookup" --> CAT[(ProductCatalog<br/>CouponBook — mocked)]
    SVC --> REPO[eventsourcing.EventSourcedRepository]
    REPO -- "decide / evolve" --> AGG[domain.Cart]
    REPO -- "append(expectedVersion)" --> ES[(EventStore<br/>InMemory · File)]
    REPO -- "load / save" --> SS[(SnapshotStore<br/>InMemory · File)]
    ES -- "readAll(afterPosition)" --> RUN[ProjectionRunner]
    RUN --> P1[CartSummaryProjection]
    RUN --> P2[ProductStatsProjection]
    RUN --> P3[SalesReportProjection]
```

| Package | Responsibility |
|---|---|
| `eventsourcing` | Generic kernel: `Aggregate`, `EventStore` contract and `ExpectedVersion`, `EventSourcedRepository` (load, decide, append, retry, snapshot), `SnapshotPolicy`, `Projection` and `ProjectionRunner`. Knows nothing about carts. |
| `domain` | `Cart` aggregate, events, commands, and the value types `Money`, `Sku` and `CartId`. Pure code with no I/O. |
| `codec` | `Record` text format, the event and snapshot codecs, and upcasters. |
| `store` | `InMemoryEventStore`, `FileEventStore` (durable log), `FileSnapshotStore`. |
| `projection` | The read models. |
| `app` | `CartService`, which enriches user intents with catalog data, plus mocked catalog and coupons. |
| `cli` | Argument parsing, dispatch, rendering, demo. |

### Command flow

1. `CartService.addItem` looks up the current price and builds `AddItem(sku, qty, price)`.
2. The repository loads the latest snapshot that is not ahead of the log, then replays the events
   after it.
3. `Cart.decide(state, command)` either returns events or throws `CartRuleViolation`.
4. The events are appended with `ExpectedVersion.Exactly(loadedVersion)`. If another writer got
   there first, the store throws `ConcurrencyException`. The repository then **reloads and decides
   again** against the fresher state, up to `maxAttempts` times.
5. If the append crossed a snapshot boundary, the new state is saved as a snapshot.

## Concepts and design decisions

**Decide/evolve aggregate.** All business rules live in `decide`, which is pure and never mutates.
`evolve` applies facts and must never throw. It even tolerates a quantity change for a missing
line, because rejecting a stored event would make history unreadable. Tests are written in the
given-events, when-command, then-events style, with no mocks.

**Events carry their own context.** `ItemAdded` stores the unit price and `CartCheckedOut` stores
the charged total. Replaying never calls the catalog or re-applies pricing rules, so history stays
correct when prices or rounding rules change. The trade-off is larger events and some duplicated
data.

**Optimistic concurrency per stream.** Each stream has its own version, so writers to different
carts never contend. On a conflict the repository retries the whole cycle instead of re-appending
the same events, so the command is re-validated against the new state. A test drives eight threads
at the same expected version and checks that exactly one wins.

**A durable log with atomic batches.** `FileEventStore` writes one line per event. Each line holds
a CRC32, the global position, stream, version, timestamp, a commit flag and the payload. Only the
last event of an append batch has `commit=1`. On open, the store does the following:

- It truncates a torn final line, or a batch that has no commit marker, so a crash part-way
  through a two-event append leaves neither event behind.
- It refuses to open with `CorruptLogException` when a damaged line is followed by committed data.
  That is real corruption, and dropping data silently would be worse.

The whole log is indexed in memory on open. That keeps reads simple and fast, but limits the store
to logs that fit in RAM and to a single process (there is no file lock).

**Snapshots are a cache, not a source of truth.** `SnapshotPolicy.everyNEvents(n)` fires when the
version crosses a multiple of `n`, so it also fires when one batch jumps past the boundary.
Snapshots are written to a temp file and atomically renamed. When a snapshot is unreadable, from a
newer schema, or claims a version ahead of the log, it counts as missing, and loading falls back to
a full replay. Snapshots are not upcast: when you change the state shape, bump
`CartStateCodec.SCHEMA_VERSION` and old snapshots expire on their own. Correctness never depends on
them. A seeded property test checks that snapshot-plus-tail equals a full replay across 40 random
histories and snapshot intervals, including after reopening from disk.

**Schema evolution with upcasters.** Stored events are immutable, so the code adapts as it reads
them. `ItemAdded@1` stored `price=12.50` (dollars as a string). `ItemAdded@2` stores
`unitPriceCents=1250`. The `itemAddedV1toV2` upcaster rewrites v1 records during decoding, and new
writes always use the latest version. An unknown version fails loudly.

**Projections are disposable.** Each projection keeps only the state its queries need. For
example, `ProductStatsProjection` tracks its own per-cart quantities so it can work out
"purchased" at checkout, without ever touching the aggregate. `ProjectionRunner` keeps a
global-position checkpoint, so `catchUp()` is incremental and idempotent. `rebuild()` resets the
projection and replays from position 0, and a test checks that the rebuilt model equals the one
maintained incrementally.

**Other details.**

- `Money` is a `Long` count of cents with overflow-checked arithmetic, and percentages round
  half-up.
- `Sku` and `CartId` are validated value classes. `CartId` also stops path traversal into the
  snapshot directory.
- The CLI takes its streams and environment as parameters, so it is tested in-process. Exit codes
  are `0` for ok, `1` for a rejected command, `2` for a usage error and `3` for a corrupt log.

### Trade-offs and limits

- Reads come from projections that the CLI rebuilds on every `report`. A long-running service
  would keep the projections in memory and call `catchUp()` after each append, which gives
  eventual consistency.
- `ExpectedVersion.Any` exists but the repository never uses it. It is there for importers and
  tests.
- The demo catalog and coupon book are in-memory stand-ins for external services.

## Build, run, test

This needs JDK 21. The Gradle build uses Kotlin 2.0.21 and JUnit 4:

```bash
gradle test                       # 56 tests
gradle run --args="demo"
gradle installDist && build/install/cart/bin/cart --data ./cart-data open web-1 alice
```

Without access to the Gradle plugin portal, `./run-tests.sh` compiles the code and runs the same
suite. It uses the Kotlin compiler and JUnit jars bundled with any Gradle 8.x distribution. This is
how the suite was run while writing the project, and all 56 tests pass:

```bash
./run-tests.sh                    # or ./run-tests.sh /path/to/gradle/lib
java -cp /opt/gradle/lib/kotlin-stdlib-2.0.21.jar:build/manual/main cart.cli.MainKt demo
```

CLI options: `--data DIR` (default `$CART_DATA_DIR` or `./cart-data`) and `--snapshot-every N`
(default 5; `0` turns snapshots off). Run `cart --help` to list the commands.

### What the tests cover

| Suite | Focus |
|---|---|
| `CartAggregateTest` | Every business rule in given/when/then form, idempotent no-ops, derived totals |
| `ValuesAndCodecTest` | Money rounding and overflow, ID validation, round-trips, escaping, v1→v2 upcast, malformed records |
| `EventStoreContract` (two subclasses) | One contract run against both stores: positions, read bounds, conflicts, 8-thread race |
| `FileEventStoreRecoveryTest` | Reopening, commit markers, torn line, half-written batch rollback, corruption detection |
| `RepositoryAndSnapshotTest` | Snapshot policy, tail-only replay, snapshot ahead of log, conflict retry and give-up, file snapshot cache misses |
| `ProjectionTest` | Each read model, incremental idempotent catch-up, rebuild equals incremental |
| `ReplayPropertyTest` | Seeded random histories on durable stores: snapshot load equals full replay equals reopened store; invariants |
| `CliTest` | Multi-invocation session on disk, exit codes, no-op output, demo, corrupt-log handling |

## Possible extensions

- A PostgreSQL `EventStore` with `UNIQUE(stream_id, version)` for concurrency control. It would
  only need to subclass `EventStoreContract` to inherit the whole test suite.
- Persistent projection checkpoints and push-based subscriptions instead of polling `readAll`.
- Process managers, for example to emit `CartAbandoned` after 24 hours of inactivity, driven by a
  clock projection.
- Event metadata such as correlation and causation IDs and the user, for auditing.
- Log compaction or archiving for checked-out carts, together with snapshot-only cold storage.
