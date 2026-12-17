# 055 · Transaction Isolation Demo

**Stack:** Java 21 + PostgreSQL (plain JDBC, no framework) · **Level:** Intermediate · **Area:** Databases

Concurrency bugs are hard to learn from because they show up once in a thousand
runs. This lab makes them happen **every time**. It drives two real PostgreSQL
transactions through a fixed interleaving, measures whether the anomaly happened,
and then runs the same story with a fix in place: a stricter isolation level, a
lock, a version check or a constraint.

```console
$ ./run.sh show lost-update/repeatable-read
Lost update: overwriting a concurrent change without having seen it
lost-update/repeatable-read
REPEATABLE READ with retry: first updater wins

  T1                              | T2
  ------------------------------  | ------------------------------
  BEGIN REPEATABLE READ           |
  SELECT balance -> 100           |
                                  | BEGIN REPEATABLE READ
                                  | SELECT balance -> 100
  UPDATE balance = 70             |
  COMMIT                          |
                                  | UPDATE balance = 50 -> ERROR 40001 could not serialize access due to concurrent update
                                  | ROLLBACK
                                  | (conflict: run the transaction again)
                                  | BEGIN REPEATABLE READ
                                  | SELECT balance -> 70
                                  | UPDATE balance = 20
                                  | COMMIT

PREVENTED: 100 - 30 - 50 should leave 20; the account holds 20
```

## Results

Measured on PostgreSQL 16. ❌ means the anomaly happened, ✅ that it was prevented.

| Anomaly | Read committed | Repeatable read | Serializable | Other fixes tried |
| --- | :-: | :-: | :-: | --- |
| Dirty read | ✅ | | | ❌ cache written before commit · ✅ cache written after commit |
| Non-repeatable read | ❌ | ✅ | | ✅ `SELECT FOR SHARE` |
| Phantom | ❌ | ✅ | | |
| Lost update | ❌ | ✅ + retry | | ✅ `SELECT FOR UPDATE` · ✅ atomic `UPDATE` · ✅ version check |
| Write skew | ❌ | ❌ | ✅ + retry | ✅ `SELECT FOR UPDATE` on every row the rule reads |
| Double booking | | ❌ | ✅ + retry | ❌ `SELECT FOR UPDATE` on the clashing rows · ✅ lock the parent row · ❌ the same lock at repeatable read · ✅ exclusion constraint |

A blank cell was not run. `./run.sh matrix` produces all 24 results with their evidence and exits
with status 1 if PostgreSQL ever disagrees with the expectation.

### Four results worth a closer look

**PostgreSQL has no dirty reads, so the lab had to cheat.** `READ UNCOMMITTED` is
accepted and reported back by `SHOW transaction_isolation`, yet it behaves like
`READ COMMITTED`, because MVCC always has an older committed version to show.
Applications can still bring the anomaly back by copying uncommitted data
somewhere that does not roll back. `dirty-read/cache-before-commit` does this with
a cache, and an after-commit hook fixes it.

**Repeatable read does not stop write skew.** Two doctors each check that someone
else is on call, and each then updates only *their own* row. No row is written
twice, so snapshot isolation sees no conflict, and nobody is left on call.

**You cannot lock a row that does not exist.** `SELECT ... FOR UPDATE` fixes the
doctors, but not the meeting room: the clashing booking has not been inserted yet,
so the query locks nothing. Either lock something that does exist (the room), or
let the database keep the rule with an `EXCLUDE` constraint.

**A correct lock plus a stricter level can be wrong.** At `READ COMMITTED`, locking
the room works. At `REPEATABLE READ` the *same code* double-books:

```console
  T1                              | T2
  ------------------------------  | ------------------------------
  BEGIN REPEATABLE READ           |
  SELECT room FOR UPDATE          |
                                  | BEGIN REPEATABLE READ
                                  | SELECT room FOR UPDATE ... waits for a lock
  SELECT count(*) in 10-12 -> 0   |
  INSERT Ada 10-12                |
  COMMIT                          |
                                  | ... continues: SELECT room FOR UPDATE
                                  | SELECT count(*) in 11-13 -> 0
                                  | INSERT Ben 11-13
                                  | COMMIT
```

T2's snapshot was taken before it started waiting, so after the wait it still
cannot see Ada's booking. T1 only locked the room and did not change it, so
PostgreSQL has no conflict to report either.

## Choosing a fix

| Fix | Good when | Cost |
| --- | --- | --- |
| Atomic `UPDATE x = x - n` | the new value can be written in SQL | none to speak of; use it first |
| Constraint (`CHECK`, `UNIQUE`, `EXCLUDE`) | the rule can be declared | the application must translate the error |
| `SELECT FOR UPDATE` | conflicts are common and the rows exist | waiting, and deadlocks if the lock order varies |
| Version column | there is user think time between read and write | the caller must handle conflicts |
| Serializable | the rule spans rows or tables | every transaction needs a retry loop, and all writers involved must be serializable |

The `stress` command compares the lost-update fixes when every client wants the same row:

```console
$ ./run.sh stress
8 workers, 200 withdrawals each, all from one account

STRATEGY                 COMMITTED  LOST  RETRIES  COMMITS/S
read-committed           1600       1339  0        2272
repeatable-read + retry  1600       0     831      2674
serializable + retry     1600       0     617      3492
version check + retry    1600       0     418      3484
select for update        1600       0     0        2580
atomic update            1600       0     0        4056
```

The `LOST` column is the point: without protection, 84% of the withdrawals reported
as successful left no trace. The throughput column varies a lot between runs, and
strategies run one after another in a JVM that is still warming up, so read it as
an order of magnitude and not as a ranking.

## How it works

```mermaid
flowchart LR
    App[App · CLI] --> Lab[Laboratory] --> Cat[Catalog<br/>24 experiments]
    App --> Stress[HotAccountStress] --> Runner[TransactionRunner<br/>retry + backoff]
    Cat --> Scen[scenario.*<br/>scripts]
    Scen --> Stage
    Stage --> T1[Session T1<br/>thread + connection]
    Stage --> T2[Session T2<br/>thread + connection]
    T1 & T2 --> PG[(PostgreSQL)]
    Mon[LockMonitor] -- pg_blocking_pids --> PG
    T2 -. "is it waiting?" .-> Mon
```

| Package | Responsibility |
| --- | --- |
| `db` | connection settings, schema, fixtures, the account SQL |
| `interleave` | runs steps of two transactions in an exact order and records the timeline |
| `scenario` | one class per anomaly: the story, the variants and how to judge the outcome |
| `experiment` | the catalog, the verdicts, and running an experiment on fresh data |
| `tx` | the production-style retry loop |
| `stress` | the same fixes under real, unscripted contention |
| `report` | text output |

## Design decisions and trade-offs

- **The server is asked, the script does not sleep.** When a step should block, the
  script polls `pg_blocking_pids()` until PostgreSQL confirms it. A `Thread.sleep`
  would be shorter, but slow when generous and flaky when not. The tests check that
  four runs of each experiment give identical timelines.
- **Verdicts come from the data.** An experiment is judged by the committed state or
  by the values actually read, never by which code path ran. Separate tests check
  that each fix worked for the stated reason, for example that the error was `40001`.
- **The same script runs at different levels.** The lost-update, write-skew and
  booking scripts take the isolation level as a parameter, so the level is the only
  thing that differs between the failing run and the fixed one.
- **Database errors are values in scripts** (`StepResult`, a sealed interface), since an
  aborted transaction is an expected outcome there. In `TransactionRunner`, which is
  written like production code, they stay exceptions.
- **The whole transaction is retried, never one statement**, because its values came from
  a snapshot now known to be stale. Only `40001`, `40P01` and stale versions are retried.
  A connection lost during `COMMIT` is not: the client cannot tell whether it was applied.
- **Backoff uses full jitter**, so transactions that collided once do not wake up together.
- **Plain JDBC instead of an ORM.** An ORM would hide the statements this project is about.
- **It is careful with your database.** Everything lives in an `isolation_lab` schema, and an
  advisory lock stops two labs from resetting each other's tables.

## Build, run, test

You need JDK 21 and a PostgreSQL server (tested with 16).

**With Docker and Maven**

```bash
docker compose up -d --wait
mvn test
mvn -q compile exec:java -Dexec.args="matrix"
```

**With neither**, using Debian/Ubuntu packages:

```bash
sudo apt install openjdk-21-jdk postgresql libpostgresql-jdbc-java junit5
scripts/with-temp-postgres.sh ./run-tests.sh      # starts and removes a throwaway server
scripts/with-temp-postgres.sh ./run.sh matrix
```

| Command | Does |
| --- | --- |
| `list` | lists the experiments (no database needed) |
| `matrix` | runs all of them and compares with the expected result |
| `show <experiment>` | runs one and prints its timeline |
| `stress [workers] [withdrawals]` | compares the lost-update fixes under contention |

Set `LAB_DB_URL`, `LAB_DB_USER` and `LAB_DB_PASSWORD` to use another server; the defaults match
`docker-compose.yml`. Exit codes: 0 as expected, 1 unexpected result, 2 wrong usage, 3 database error.

The 102 tests run against a real server. There is no in-memory substitute, since PostgreSQL's own
concurrency control is what is being tested, and without a server the tests fail instead of being
skipped. They were last run with the second method. The Maven build could not be run in the
environment where this was written, because Maven Central was not reachable from it.

## Possible extensions

- The read-only serialization anomaly, where a transaction that only reads makes the difference
- `SELECT ... FOR UPDATE SKIP LOCKED` as a job queue, and advisory locks as another fix
- The same catalog on MySQL/InnoDB, where several cells of the table come out differently
- False positives of `SERIALIZABLE`: how table size and indexes change the number of aborts
