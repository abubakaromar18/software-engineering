# 059 · CQRS Library System

A lending library built with **Command Query Responsibility Segregation** in C# / .NET 8.
Commands (add a book, borrow, renew, return) go to a write model that enforces every business
rule against small, consistent aggregates. Queries (search the catalogue, "my loans", what is
overdue, most popular titles) read **denormalised views** that projections build from the event
log. The two sides share nothing but the log, and the gap between them (eventual consistency)
is visible and controllable instead of hidden.

```text
== 1. Commands write; the read model has not caught up yet
Write side is at log position 5.
Catalog query (no MinPosition): 0 books, as of position 0.
Catalog query (MinPosition 5): 3 books, as of position 5, stale: False.
```

## Architecture

```mermaid
flowchart LR
    UI[Caller] -- "command" --> CB[CommandBus<br/>validation → retry-on-conflict]
    CB --> CH[CommandHandlers]
    CH -- "load / save (optimistic)" --> WS[(Write DB<br/>aggregate rows + versions)]
    WS -- "same transaction" --> LOG[(Event log / outbox<br/>global positions 1..n)]
    LOG -- "read after checkpoint" --> PE[ProjectionEngine<br/>single writer, fault isolation]
    PE --> P1[CatalogProjection]
    PE --> P2[MemberLoansProjection]
    PE --> P3[DueDateProjection]
    UI -- "query (+ MinPosition)" --> QB[QueryBus]
    QB --> QH[QueryHandlers]
    QH -- "lock-free snapshot" --> P1 & P2 & P3
    CB -. "CommandResult(Position)" .-> UI
```

| Project | Depends on | Role |
|---|---|---|
| `Library.Domain` | – | Aggregates `Book` and `Member`, value objects (`Isbn`, `MemberId`, `LoanId`), `LoanPolicy`, domain events. |
| `Library.Messaging` | Domain | `CommandBus` with middleware, `QueryBus`, `ValidationMiddleware`, `IEventLog`, `EventEnvelope`. |
| `Library.WriteModel` | Messaging | Commands, validators, handlers, `IWriteStore`, `RetryOnConflictMiddleware`. |
| `Library.ReadModel` | Messaging | Views, projections, `ProjectionEngine`, queries, query handlers. **No reference to the write model.** |
| `Library.Infrastructure` | Write + Read | `InMemoryWriteDatabase` (state + outbox), `ManualClock`, and `LibrarySystem`, the composition root. |
| `Library.Cli` | Infrastructure | Scripted demo. |

The split is enforced by project references and checked by `ArchitectureTests`.

## Concepts and design decisions

**Separate models for writing and reading.** The write model is shaped for invariants: a
`Member` knows its open loans and limits, a `Book` its stock, and each loads by id. The read
model is shaped for screens: `BookAvailabilityView` already has "2 of 3 available, borrowed 7
times", `MemberLoansView` already has the titles, so every query is a lookup or a scan with no
joins and no domain logic.

**Commands return a position, not data.** `CommandResult` holds only the log position of the
last event written. IDs are client-generated (`BorrowBook.LoanId` is a GUID chosen by the
caller), so the caller never needs anything else back, and a retried command cannot create a
second loan by accident (`DuplicateLoan`).

**Read-your-writes on request.** Every query takes an optional `MinPosition`. Pass the
position a command returned and the handler waits (up to `ConsistencyTimeout`) for that
projection to catch up. If it doesn't in time, the answer comes back with `IsStale = true`
and the caller decides whether to show "updating…" or retry. Omit it and the query never
waits. Consistency is a choice made at each call site.

**Transactional outbox.** `InMemoryWriteDatabase.SaveAsync` checks every aggregate's version,
then writes the new state *and* appends the events under one lock (standing in for one DB
transaction). Either both happen or neither does, so the read side can't miss a committed change
or see an uncommitted one. Positions are global and gap-free.

**Optimistic concurrency with automatic retry.** Each row has a version. A save with a stale
version throws `ConcurrencyException` and writes nothing. `RetryOnConflictMiddleware` re-runs
the whole handler, which reloads the aggregates and re-checks the rules against the winner's
state. `Concurrent_borrowers_never_overbook_the_last_copies` sends 12 parallel borrows at
a title with 3 copies: exactly 3 succeed and the rest get `NoCopiesAvailable`.

**Projections are pure folds over immutable state.** `Projection<TState>` stores
`(state, checkpoint)` as a single immutable snapshot and swaps the reference on every event.
This gives three properties without any locking in the projection code:
- readers are lock-free and always see a state that matches its position;
- applying an event is atomic, so if `Evolve` throws, nothing changes;
- redelivery is harmless, because events at or before the checkpoint are skipped (idempotency).

**Event-carried state transfer.** `BookBorrowed` includes the book title, so
`MemberLoansProjection` never has to look anything up. `DueDateProjection` keeps its own private
member-name table instead of reading another projection, so the projections stay independent
and can be rebuilt in any order.

**Read-time vs. projection-time computation.** "Overdue" depends on *today*, which no
projection can know when it processes an event. So `DueDateProjection` maintains a due-date
ordered index, and `GetOverdueLoans` computes days overdue from the query-time clock as a
prefix scan.

**Operability: fault isolation, health and rebuilds.** If a projection throws, the engine
quarantines it: the fault is recorded, its checkpoint is frozen, and the others keep running.
`Status` reports position, lag and fault per projection. `RebuildAsync` resets one projection
and replays the log into it (after fixing a bug, or to add a new view); the others skip the
replayed events because of their checkpoints.

**Two validation layers.** `ValidationMiddleware` rejects malformed commands (bad ISBN
checksum, empty title, out-of-range copies) with *all* errors at once and before any I/O. Rules
that need state (loan limit, overdue items, stock) live in the aggregates and raise
`DomainException` with a stable `Code`.

**Testable time.** Everything takes a `TimeProvider`. Tests and the demo use `ManualClock` to
jump to due dates.

### Trade-offs

- **Two aggregates in one transaction.** `BorrowBook` changes a `Member` and a `Book`
  atomically, because the stock check must be strongly consistent and a single store makes that
  cheap. Across services or databases this would become a saga with a reservation step.
- **In-memory stores.** The write DB and the projections live in memory, so state is lost on
  restart. With a real database, the projection state and its checkpoint must be committed in the
  same transaction to keep the idempotency guarantee. The fold design maps directly onto
  "UPDATE view rows + UPDATE checkpoint" in one transaction.
- **State-stored write model, not event sourcing.** The write side persists current state and
  the events are an outbox, not the source of truth. That keeps aggregates simple, but the log
  can't rebuild the *write* model. (Project 060 is the event-sourced counterpart.)
- **One applier for all projections.** Simple and ordered, but a slow projection delays the
  others. Per-projection workers would trade that for more moving parts.
- **Eventual consistency is visible to callers.** That is the point, but every UI that writes
  then reads has to pass `MinPosition` or accept stale reads.

## Build, run, test

Requires the .NET 8 SDK. The production projects use only the base class library, with no NuGet
packages.

```bash
dotnet run --project src/Library.Cli   # the demo (or: make demo)
./run-tests.sh                         # xUnit via dotnet test; falls back to offline mode without NuGet
make test-offline                      # force the offline runner
dotnet test tests/Library.Tests        # plain xUnit
```

**About the offline test host.** This project was built in a sandbox where `api.nuget.org` was
blocked, so xUnit could not be restored. `tests/OfflineTestHost` compiles the *same*
`Library.Tests` sources against `MiniXunit.cs` (a small shim for the `[Fact]`/`[Theory]`/
`Assert` subset the suite uses) and runs them by reflection. All 62 cases pass:

```text
==> NuGet unavailable or --offline: running Library.Tests with the MiniXunit shim
Passed: 62, Failed: 0, Total: 62 (468 ms)
```

The xUnit project (`tests/Library.Tests`) itself could not be restored or run in that sandbox.
On a machine with NuGet access, `dotnet test` runs the same cases.

What the tests cover:

| Area | Examples |
|---|---|
| Domain | ISBN-10/13 checksums and normalisation, loan limit, overdue blocks borrowing, renewal limit, capped fines |
| Messaging | middleware order, every validation error reported, retry stops at the attempt limit |
| Write DB | version conflicts write nothing (all-or-nothing), no aliasing of stored state, gap-free positions |
| Projections | each view's fold, idempotent redelivery, failed event leaves state untouched, reset |
| Engine | batching, fault quarantine and recovery by rebuild, rebuild equals live state, wait-for-position, background loop |
| End-to-end | stale vs. fresh reads, read-your-writes, search/paging, overdue by query-time clock, parallel borrowers |
| Architecture | read side ↛ write side, write side ↛ read side, domain depends on nothing |

## Example output

`dotnet run --project src/Library.Cli` (captured):

```text
== 2. Borrowing: business rules run on the write side only
  rejected [loan.limit-reached]: Ada Lovelace already has 2 books on loan.
  rejected [book.no-copies-available]: No copies of 'Design Patterns' are available.
  invalid: Isbn: must be a valid ISBN-10 or ISBN-13
Ada Lovelace: 2 of 2 loans
  Clean Code           due 2026-12-15
  Design Patterns      due 2026-12-15

== 3. Time passes: overdue loans are computed at query time
Alan renewed his loan on day 10.
Overdue on 2026-12-20:
  Ada Lovelace   Clean Code           due 2026-12-15  5 days late
  Ada Lovelace   Design Patterns      due 2026-12-15  5 days late
Ada returned Clean Code; fines charged so far: 1.25

== 4. Rebuild a projection from the log
Popular books identical after rebuild: True
  9780132350884  Clean Code                               1/2 available, borrowed 2x
  9780201633610  Design Patterns                          0/1 available, borrowed 1x

== 5. Projection health
  catalog       position  10  lag 0  healthy
  member-loans  position  10  lag 0  healthy
  due-dates     position  10  lag 0  healthy
```

## Possible extensions

- Persist the write side in PostgreSQL (state table + outbox table in one transaction) and the
  views in a separate store, with checkpoints committed alongside view updates.
- Publish the outbox to a broker (Kafka, RabbitMQ) and run projections as separate processes.
- Add an ASP.NET Core API: `POST /commands/*` returning `202 Accepted` with the position in a
  header, and `GET` endpoints honouring an `X-Min-Position` header.
- Reservations and holds, modelled as a process manager reacting to `BookReturned`.
- Versioned event schemas with upcasters, so old log entries survive model changes.
- Per-projection workers and a lag metric exported to Prometheus.
