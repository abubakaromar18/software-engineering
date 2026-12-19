# 057 · Hexagonal Architecture Bank

**Stack:** Java 21 (JDK only; H2/PostgreSQL drivers at runtime) · **Level:** Intermediate · **Area:** Architecture

A small banking core (accounts, deposits, withdrawals with overdrafts, atomic transfers and an
append-only ledger) built with **ports and adapters** (hexagonal architecture). The business logic
has no idea how it is called or where data lives. A config flag swaps:

- **driving adapters:** a JSON REST API (JDK `HttpServer`, virtual threads) or an interactive CLI
- **driven adapters:** an in-memory store or SQL via JDBC (embedded H2, or PostgreSQL)

The core is the same code in all four combinations, and the test suite proves it: one
**contract test suite** runs against both persistence adapters, and a **dependency-rule test**
fails the build if any code points the wrong way.

```console
$ ./run.sh --mode=cli --persistence=jdbc
bank> open "Ada Lovelace" 100
opened 5fbb7d73-af3b-4629-beb7-1297370d70eb for Ada Lovelace, balance 100.00
bank> open Grace 0 50
opened 986dfff9-0d13-4a26-b670-cd00b00107c4 for Grace, balance 0.00
bank> transfer 5fbb7d73-… 986dfff9-… 30
transferred 30 (ref 4f36…): 5fbb7d73-… now 70.00, 986dfff9-… now 30.00
```

## Architecture

```mermaid
flowchart LR
    subgraph driving["Driving adapters (adapter.in)"]
        REST["RestAdapter<br/>HttpServer + JSON"]
        CLI["CliAdapter<br/>REPL"]
    end
    subgraph core["Application core"]
        direction TB
        IN(["port.in<br/>OpenAccount · Deposit · Withdraw<br/>Transfer · AccountQuery"])
        SVC["service.BankService<br/>tx boundaries · retries · ledger"]
        DOM["domain<br/>Account · Money · LedgerEntry"]
        OUT(["port.out<br/>AccountRepository · LedgerRepository<br/>TransactionManager · IdGenerator"])
        IN --> SVC --> DOM
        SVC --> OUT
    end
    subgraph driven["Driven adapters (adapter.out)"]
        MEM["memory<br/>HashMap + lock + snapshot"]
        JDBC["jdbc<br/>H2 / PostgreSQL"]
        UUID["id<br/>UUIDs"]
    end
    REST --> IN
    CLI --> IN
    MEM -. implements .-> OUT
    JDBC -. implements .-> OUT
    UUID -. implements .-> OUT
    CFG["config.Wiring<br/>composition root"] --> REST & CLI & SVC & MEM & JDBC
```

```
src/main/java/dev/omar/bank/
├── domain/                  Account, Money, AccountId, LedgerEntry, rule exceptions (JDK only)
├── application/
│   ├── port/in/             use-case interfaces + commands, AccountNotFound, Conflict
│   ├── port/out/            repository, transaction, id ports + ConcurrentUpdateException
│   └── service/             BankService (implements port.in using port.out), RetryPolicy
├── adapter/
│   ├── in/rest/             RestAdapter, Representations (wire format), Json (tiny codec)
│   ├── in/cli/              CliAdapter, CommandLine (quote-aware tokenizer)
│   ├── out/memory/          InMemoryStore, repositories, lock + snapshot TransactionManager
│   ├── out/jdbc/            JDBC repositories, thread-bound transactions, schema init
│   └── out/id/              UuidIdGenerator
└── config/                  AppConfig (env + args), Wiring (composition root), Main
```

### The dependency rule (enforced by `DependencyRuleTest`)

| From | May depend on |
|---|---|
| `domain` | the JDK only |
| `application.port.*` | `domain` |
| `application.service` | `domain`, `application.port.*` |
| `adapter.in.X` | `domain`, `application.port.in`, itself |
| `adapter.out.X` | `domain`, `application.port.out`, itself |
| `config` | anything (it is the composition root) |

The test reads every production source file and checks each `dev.omar.bank.*` reference, fully
qualified names included. Add `import dev.omar.bank.adapter.out.memory.InMemoryStore;` to the REST
adapter and the build fails with
`RestAdapter.java: adapter.in.rest -> adapter.out.memory`.

## Concepts and design decisions

**Ports owned by the core.** The interfaces live in `application.port` and are written in domain
terms (`Account update(Account)`, not `executeUpdate(String sql)`). Adapters implement or call
them. That inversion means adding gRPC, or moving to MongoDB, touches exactly one new package plus
one `switch` arm in `Wiring`.

**Rich, immutable domain model.** `Account` is a record that enforces its own invariants
(non-blank owner, non-negative overdraft limit, balance never below `-overdraftLimit`) and returns
a new instance from `deposit`/`withdraw`. Immutability is what makes the in-memory adapter's
rollback a shallow copy of two collections. `Money` is `BigDecimal` at scale 2 and **rejects**
fractional cents rather than rounding them.

**Transactions as a port.** The core says *what* must be atomic (`inTransaction(() -> ...)`), and
adapters decide *how*: the JDBC adapter binds a connection to the thread and commits or rolls back.
The in-memory adapter takes a global lock and restores a snapshot on failure. Both support nested
calls joining the outer unit of work, and the contract suite checks rollback, nesting and
"no repository use outside a transaction" for each.

**Optimistic concurrency with retries.** Every account has a `version`. Updates are
`UPDATE ... WHERE id = ? AND version = ?`, and zero rows means `ConcurrentUpdateException`.
`BankService` re-runs the whole unit of work (fresh reads included) under a `RetryPolicy` with
capped exponential backoff and full jitter. When it gives up, it throws the driving-side
`ConflictException` (HTTP 409), so adapters never see persistence exceptions.

**Deadlock-free transfers.** A transfer always writes the account with the lower id first. Two
opposite transfers (A→B, B→A) therefore take row locks in the same order and cannot deadlock, and
a unit test pins that order.

**Errors translated at the edge.** Each driving adapter maps exceptions in one place. REST's
`toErrorResponse` is a pattern-matching `switch`: invalid amount or malformed JSON → 400, unknown
account → 404, insufficient funds or other rule violations → 422, conflict → 409, anything else →
500 with a generic message (details go to the log, not the client).

**Wire format belongs to the adapter.** `Representations` maps domain objects to JSON maps.
Amounts go out as strings (`"12.50"`) so no client parses money as a float, and they are accepted
as strings or numbers coming in. The domain has no serialization annotations.

**Deterministic tests via ports.** `Clock` and `IdGenerator` are injected, so tests get fixed
timestamps and ids `id-1, id-2, ...`.

### Trade-offs

- **More types than a layered CRUD app.** Seven interfaces for a handful of operations is
  overhead a small app might not need. It pays off once there is more than one adapter on either
  side, or when the core must be tested without infrastructure.
- **`BankingOperations` aggregate port.** Both driving adapters expose the whole API, so they take
  one interface that extends all five use cases. The use cases stay separate, so a narrower
  adapter can depend on just one (Interface Segregation).
- **Global lock in memory.** It is trivially serializable but serializes all traffic. That is
  fine for tests and demos, and it is the reason the SQL adapter exists.
- **Optimistic vs pessimistic locking.** Optimistic locking needs no locks while reading, but it
  can starve under heavy contention on hot accounts (the stress test treats `ConflictException`
  as a legitimate "busy, retry later" result). `SELECT ... FOR UPDATE` would trade that for
  blocking.
- **Hand-rolled JSON and dependency checks.** These keep the build JDK-only. Jackson and ArchUnit
  would be more robust, and because of the architecture, swapping either one is a contained change.
- **Thread-bound JDBC connection.** It keeps `Connection` out of every port signature, but the
  work must stay on one thread. That holds here, and virtual threads don't change it.
- **Single currency.** `Money` has no currency field. Multi-currency would need a `Currency` on
  `Money` and an FX port.

## Build, run, test

Requirements: JDK 21. JUnit 5 and H2 come from Maven, or from distro packages for the no-Maven
scripts (`apt install junit5 libh2-java`).

```bash
# Maven
mvn test
mvn compile exec:java -Dexec.args="--mode=cli --persistence=jdbc"

# No Maven (what was used to verify this project)
./run-tests.sh                 # 66 tests, about 2 s
./run.sh                       # REST on :8080, in-memory
./run.sh --mode=cli --persistence=jdbc
./run.sh --persistence=jdbc --jdbc-url='jdbc:h2:./target/bankdb'   # persists to disk
```

Configuration comes from `BANK_*` environment variables, and `--key=value` arguments override them:

| Arg / env | Values | Default |
|---|---|---|
| `--mode` / `BANK_MODE` | `rest`, `cli` | `rest` |
| `--persistence` / `BANK_PERSISTENCE` | `memory`, `jdbc` | `memory` |
| `--jdbc-url` / `BANK_JDBC_URL` | any JDBC URL | `jdbc:h2:mem:bank;DB_CLOSE_DELAY=-1` |
| `--jdbc-user`, `--jdbc-password` | | `sa`, empty |
| `--port` / `BANK_PORT` | 0–65535 | `8080` |

**PostgreSQL:** the schema is portable SQL. `docker compose up -d`, then
`./run.sh --persistence=jdbc --jdbc-url=jdbc:postgresql://localhost:5432/bank --jdbc-user=bank --jdbc-password=bank`
(with the PostgreSQL driver jar on the classpath; Maven includes it). The automated tests use
embedded H2, so they need no Docker.

### REST API

| Method & path | Body | Success |
|---|---|---|
| `POST /accounts` | `{"owner", "initialDeposit"?, "overdraftLimit"?}` | 201 account |
| `GET /accounts/{id}` | | 200 account |
| `POST /accounts/{id}/deposits` | `{"amount"}` | 200 account |
| `POST /accounts/{id}/withdrawals` | `{"amount"}` | 200 account |
| `GET /accounts/{id}/statement` | | 200 account + entries |
| `POST /transfers` | `{"from", "to", "amount"}` | 201 receipt |
| `GET /health` | | 200 |

```console
$ curl -s -X POST localhost:8080/accounts -d '{"owner":"Ada","initialDeposit":"100.00"}'
{"id":"f7463d7b-…","owner":"Ada","balance":"100.00","overdraftLimit":"0.00","available":"100.00"}

$ curl -s -X POST localhost:8080/transfers -d '{"from":"f7463d7b-…","to":"ede1c929-…","amount":"30"}'
{"reference":"4f36464b-…","from":{…,"balance":"70.00",…},"to":{…,"balance":"30.00",…}}

$ curl -s -X POST localhost:8080/accounts/ede1c929-…/withdrawals -d '{"amount":"50"}' -w ' %{http_code}\n'
{"error":"insufficient_funds","message":"account ede1c929-… cannot withdraw 50.00; available 30.00"} 422
```

## Tests

| Suite | What it proves |
|---|---|
| `MoneyTest`, `AccountTest` | exact arithmetic, fractional cents rejected, overdraft and invariants |
| `BankServiceTest` | core flows with hand-written fakes for every port: ledger bookkeeping, write ordering, failed transfers change nothing, retry/give-up, backoff bounds |
| `PersistenceContract` → `InMemoryPersistenceTest`, `JdbcPersistenceTest` | **the same suite for both adapters**: round-trips, stale-version rejection, ledger order, full rollback, nested transactions, and a multi-threaded transfer stress test that conserves money |
| `RestAdapterTest`, `JsonTest` | real HTTP on an ephemeral port, status-code mapping, body-size limit, JSON edge cases |
| `CliAdapterTest` | scripted sessions, error recovery, quoting |
| `AppConfigTest` | env/arg precedence, validation, password kept out of `toString`, wiring both persistence modes |
| `DependencyRuleTest` | the hexagon's dependency rule over every production source file |

## Possible extensions

- A third driving adapter (gRPC, or a message consumer) to show that the core needs no changes.
- Idempotency keys on `POST /transfers`, stored through a new driven port.
- Event publishing (`MoneyTransferred`) through an outbox port, with a Kafka adapter.
- Multi-currency `Money` with an exchange-rate port and a mocked provider.
- Pessimistic-locking JDBC adapter (`SELECT … FOR UPDATE`) next to the optimistic one, benchmarked
  under contention.
- Replace the source-scanning rule test with ArchUnit, and the hand-rolled JSON with Jackson, in
  their adapters only.
