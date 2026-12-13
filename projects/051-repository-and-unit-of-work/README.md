# 051 · Repository & Unit of Work

**Stack:** C# 12 / .NET 8, EF Core 8 (SQLite) · **Level:** Intermediate · **Area:** Databases

A small shop backend in which every business operation is one **transactional unit of work**.
Placing an order reserves stock on several products *and* records the order; cancelling it
restocks the products *and* changes the order's status. Either all of those writes land or
none do, and two people buying the last keyboard at once can't both succeed.

The use cases only ever talk to two narrow ports, `IUnitOfWork` and aggregate-specific
repositories. Two adapters implement them:

| Adapter | Used by | How it implements the unit of work |
|---|---|---|
| `Shop.Infrastructure.EfCore` | the demo app, `Shop.EfCore.Tests` | One `DbContext` per unit of work. `SaveChanges` wraps every INSERT/UPDATE in one DB transaction; a `Version` concurrency token turns lost updates into `ConcurrencyConflictException`. |
| `Shop.Persistence.InMemory` | the fast application tests | An in-memory **test double** with the same semantics: identity map, staged changes, dirty checking, atomic commit, optimistic concurrency. No database, ~130 ms for the whole suite. |

A shared, abstract **contract test suite** runs against *both* adapters. That is the point of the
project: a fake repository is only a safe basis for tests if it behaves like the real one, so
the double has to pass the same tests EF Core does.

## Concepts demonstrated

| Concept | Where |
|---|---|
| Repository pattern: collection-like, per aggregate, no `IQueryable` leaking out | `Application/Abstractions/Repositories.cs`, `EfRepositories.cs` |
| Unit of Work: shared change tracking, one atomic commit, discard on dispose | `Application/Abstractions/UnitOfWork.cs`, `EfUnitOfWork.cs`, `InMemoryUnitOfWork.cs` |
| Ports & adapters: the application layer has no EF Core reference | `Shop.Application.csproj` |
| Identity map: one instance per id per unit of work | `InMemoryUnitOfWork.Find/Query`; EF's change tracker |
| Optimistic concurrency with a domain-managed version | `Entity.Version`, `ProductConfiguration` (`IsConcurrencyToken`) |
| Transaction boundary + retry as a separate concern | `UnitOfWorkRunner` |
| Rich domain model with invariants (no negative stock, price snapshots on lines) | `Product.cs`, `Order.cs` |
| Aggregates mapped without compromising the domain (private setters, backing fields, owned collections) | `Configurations/*.cs` |
| Faithful test doubles verified by contract tests (Liskov substitution in practice) | `tests/Shop.Tests/Persistence/UnitOfWorkContract.cs` |
| Read models instead of leaking tracked entities | `Contracts.cs` (`OrderSummary`, `ProductSummary`) |
| Testable time | `TimeProvider`, `ManualTimeProvider` |

## Architecture

```mermaid
flowchart LR
    subgraph app["Shop.Application"]
        OS[OrderService] --> R[UnitOfWorkRunner]
        CS[CatalogService] --> R
        R --> F[[IUnitOfWorkFactory]]
        F -.creates.-> U[[IUnitOfWork]]
        U --> PR[[IProductRepository]]
        U --> OR[[IOrderRepository]]
    end
    subgraph domain["Shop.Domain"]
        P[Product] --- O[Order] --- L[OrderLine]
    end
    subgraph ef["Shop.Infrastructure.EfCore"]
        EU[EfUnitOfWork] --> DB[(ShopDbContext → SQLite)]
    end
    subgraph mem["Shop.Persistence.InMemory"]
        MU[InMemoryUnitOfWork] --> MS[(InMemoryShopStore)]
    end
    U -. implemented by .-> EU
    U -. implemented by .-> MU
    app --> domain
```

One use case, start to finish:

```text
OrderService.PlaceOrderAsync
└─ UnitOfWorkRunner.ExecuteAsync          (attempt 1..MaxAttempts)
   ├─ factory.Create()                    fresh DbContext / change tracker
   ├─ Products.FindBySkusAsync(...)       loaded + tracked (identity map)
   ├─ Order.Place(...)                    product.Reserve() on each line, Version++
   ├─ Orders.Add(order)                   tracked as new
   ├─ CommitAsync()                       one transaction: UPDATE products ... WHERE Version = @v; INSERT orders, order_lines
   │    └─ ConcurrencyConflictException → dispose, replay with fresh data
   └─ dispose                             anything uncommitted is gone
```

## Design decisions and trade-offs

- **Why wrap EF Core at all?** A `DbContext` already *is* a unit of work and a `DbSet` is
  nearly a repository. The wrapper earns its keep by shrinking the surface: use cases can't
  compose arbitrary `IQueryable`s, can't call `SaveChanges` halfway through, and can be tested
  without a database. The cost is an extra layer and a query method per need
  (`FindBySkusAsync`, `ListByCustomerAsync`) instead of ad-hoc LINQ. For a CRUD-heavy app with
  little logic, using `DbContext` directly would be the better trade.
- **Specific repositories, not `IRepository<T>`.** A generic repository either exposes
  `IQueryable` (leaking EF) or is too weak to be useful. Per-aggregate interfaces state exactly
  which queries the domain relies on, which is also what the in-memory double must implement.
- **Commit is owned by the runner, not the services.** Services describe *what* changes;
  `UnitOfWorkRunner` decides *when* it is committed and retries only concurrency conflicts,
  always against a new unit of work (a `DbContext` that failed `SaveChanges` holds stale state).
  Business failures such as `InsufficientStockException` are never retried — they would fail
  the same way again. Retries are immediate; a busier system would add jittered back-off.
- **Version lives in the domain.** Every state change calls `Touch()`, so `Version` doubles as
  EF's concurrency token *and* the in-memory double's dirty flag. A database `rowversion` would
  be more tamper-proof but differs per provider and can't be mimicked by the double.
- **Order.Place mutates several aggregates.** Classic DDD would keep one aggregate per
  transaction and reserve stock via events. Here atomic stock reservation is the requirement,
  so the order and its products change together inside one unit of work — the very case the
  pattern exists for. The domain test `Place_propagates_insufficient_stock` documents the
  consequence: a failed `Place` leaves earlier reservations *in memory*, so the unit of work
  must be discarded, which the runner guarantees.
- **The in-memory double copies entities via reflection.** The store and each unit of work hold
  separate objects, exactly like database rows and materialised entities; otherwise an
  uncommitted change would leak into "the database" and the tests would lie. Reflection keeps
  `Clone` methods out of the domain; the cloner throws on any field shape it doesn't
  understand rather than silently sharing it.
- **Unique SKU is checked twice.** `CatalogService` gives a friendly error for the common case;
  the unique index is the real guarantee under concurrency (`Unique_sku_index_is_the_last_line_of_defence`).
  The double does not emulate unique indexes, which is why that test lives only in the EF suite.
- **`EnsureCreated` instead of migrations** keeps the demo self-contained; project 050 covers
  versioned schema migrations.

## Layout

```text
src/Shop.Domain/                   Entity, Product, Order/OrderLine, domain exceptions
src/Shop.Application/              ports (repositories, IUnitOfWork), UnitOfWorkRunner, use cases, read models
src/Shop.Persistence.InMemory/     in-memory store + unit of work + repositories (test double)
src/Shop.Infrastructure.EfCore/    ShopDbContext, entity configurations, EF repositories, EfUnitOfWork
src/Shop.Cli/                      demo composition root on a SQLite file
tests/Shop.Tests/                  domain, application, in-memory and contract tests (74 cases)
tests/Shop.EfCore.Tests/           contract re-run on EF Core + SQLite, mapping and end-to-end tests
tests/OfflineTestHost/             runs Shop.Tests without NuGet (see below)
```

## Build, run, test

Requires the .NET 8 SDK.

```bash
dotnet build RepositoryUnitOfWork.sln
dotnet run --project src/Shop.Cli          # SHOP_DB overrides the connection string (default: Data Source=shop.db)
dotnet test RepositoryUnitOfWork.sln       # both xUnit suites
./run-tests.sh                             # same; falls back to offline mode if NuGet is unreachable
make test-offline                          # force the offline runner
```

The EF Core tests create a private shared-cache in-memory SQLite database per test, so they
need no server and no files.

**About the offline test host.** This project was built in a sandbox where `api.nuget.org` was
blocked, so neither xUnit nor EF Core could be restored. Domain, application and the in-memory
adapter use only the base framework, so `tests/OfflineTestHost` compiles the *same*
`Shop.Tests` sources against `MiniXunit.cs` (a small shim for the `[Fact]`/`[Theory]`/
`IAsyncLifetime`/`Assert` subset the suite uses) and runs them by reflection. All 74 cases pass:

```text
==> NuGet unavailable or --offline: running Shop.Tests with the MiniXunit shim (EF Core suite skipped)
Passed: 74, Failed: 0, Total: 74 (129 ms)
```

The EF Core adapter, demo app and `Shop.EfCore.Tests` were type-checked here against API stubs
but **could not be compiled or run against the real EF Core packages in that sandbox**. Run
`dotnet test` on a machine with NuGet access to execute the EF suite.

## Example output

`dotnet run --project src/Shop.Cli` on an empty database should print the following (the demo
needs EF Core, so this is the expected output rather than a capture from the build sandbox):

```text
Stock before:
  HUB-7  USB-C hub                 $39.99    2 in stock
  KB-01  Mechanical keyboard       $89.00    5 in stock
  MS-02  Wireless mouse            $24.50   10 in stock

Placed order 3f6c… for ada@example.com: total $138.00
Rejected second order: Cannot reserve 50 x HUB-7: only 2 in stock. (MS-02 untouched)

Stock after order:
  HUB-7  USB-C hub                 $39.99    2 in stock
  KB-01  Mechanical keyboard       $89.00    4 in stock
  MS-02  Wireless mouse            $24.50    8 in stock

Cancelled order 3f6c…

Stock after cancel:
  HUB-7  USB-C hub                 $39.99    2 in stock
  KB-01  Mechanical keyboard       $89.00    5 in stock
  MS-02  Wireless mouse            $24.50   10 in stock
```

Using the double in a test:

```csharp
var store = new InMemoryShopStore();
var keyboard = new Product(Guid.NewGuid(), "KB", "Keyboard", 80m, 5);
store.Seed(keyboard);
var orders = new OrderService(new UnitOfWorkRunner(store), new ManualTimeProvider());

// Simulate another writer between our read and our commit: the runner retries.
store.BeforeCommit = () => store.Update<Product>(keyboard.Id, p => p.Restock(10));
await orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new OrderItem("KB", 2)]));
```

## Possible extensions

- Domain events collected by the unit of work and dispatched after commit (or via an outbox table).
- A PostgreSQL adapter using `xmin` as the concurrency token, with Testcontainers-based contract runs.
- Explicit `BeginTransactionAsync` for use cases that need several `SaveChanges` calls or raw SQL.
- Jittered exponential back-off and metrics for concurrency retries.
- Specification objects for repository queries once the number of query methods grows.
