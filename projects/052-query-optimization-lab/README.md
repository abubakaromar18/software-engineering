# 052 · Query Optimization Lab

**Stack:** SQL (PostgreSQL 16, PL/pgSQL, pg_trgm, pgTAP) · **Level:** Intermediate · **Area:** Databases

A reproducible laboratory for SQL performance work. It seeds a deterministic
e-commerce dataset (300k orders, 900k order items), runs a catalogue of
realistically slow queries, applies one targeted fix per case (an index or a
rewrite), and measures the result with `EXPLAIN (ANALYZE, BUFFERS)`. Findings are
written to [FINDINGS.md](FINDINGS.md), **generated from the measurements**
rather than typed by hand.

| # | Technique | Before → after (buffers) | Speed-up* |
|---|-----------|-------------------------:|----------:|
| 1 | Index the foreign-key column | 2774 → 7 | ~1400× |
| 2 | Expression index for `lower(email)` | 525 → 4 | ~3000× |
| 3 | Partial index + ORDER BY for a top-N query | 2774 → 52 | ~750× |
| 4 | Covering index (`INCLUDE`) → Index Only Scan | 179 → 4 | ~3× |
| 5 | Keyset pagination instead of `OFFSET` | 45080 → 24 | ~1300× |
| 6 | Trigram GIN index for `ILIKE '%…%'` | 525 → 31 | ~100× |
| 7 | Sargable range predicate instead of `col::date =` | 2774 → 398 | ~150× |

\* Measured at `SCALE=1` on a small cloud VM; see FINDINGS.md for full plans.

## Concepts demonstrated

- **Reading query plans** — Seq Scan vs Index / Bitmap / Index Only Scan, top-N
  sorts, `Rows Removed by Filter`, buffer counts.
- **Index design** — foreign-key indexes, expression indexes, partial indexes,
  multi-column key order matching `ORDER BY`, covering indexes, GIN + trigrams.
- **Query rewriting** — sargable predicates and keyset pagination: same data,
  same indexes, different plan.
- **Measurement discipline** — warm-up run, median of N, parallelism disabled,
  deterministic seed, buffers as a hardware-independent metric.
- **Correctness first** — every case proves with `EXCEPT ALL` (both ways) that
  the optimised query returns exactly the same multiset of rows.
- **Experiment isolation** — every lab index is named `lab_*` and dropped
  before and after each case, so cases never contaminate each other.
- **Testing SQL with SQL** — a pgTAP suite asserts plan shapes, buffer
  reductions and equivalence inside a rolled-back transaction.

## Architecture

```mermaid
flowchart LR
    subgraph shop schema
      C[customers] --- O[orders] --- I[order_items] --- P[products]
    end
    subgraph lab schema
      K[(lab.cases)] --> R[lab.run_case]
      R --> M[lab.measure<br/>EXPLAIN ANALYZE ×N]
      R --> E[lab.results_equivalent<br/>EXCEPT ALL]
      R --> X[lab.reset<br/>drop lab_* indexes]
      R --> S[(lab.results)]
      S --> V[lab.report view]
    end
    M --> O
    S --> F[report.sql → FINDINGS.md]
```

`lab.run_case(id)` performs one experiment:

```text
reset → setup_ddl → measure(before) → fix_ddl + ANALYZE → measure(after)
      → check equivalence → insert lab.results → reset
```

| File | Purpose |
|------|---------|
| `sql/00_schema.sql` | `shop` schema — deliberately only PK/unique indexes |
| `sql/01_seed.sql` | Deterministic data (`setseed`, fixed epoch), `-v scale=` |
| `sql/02_lab.sql` | Harness: tables, `measure`, `plan_nodes`, `run_case`, `report` view |
| `sql/03_cases.sql` | The case catalogue (data, not code — add a row to add a case) |
| `sql/report.sql` | Renders the latest results as Markdown |
| `test/lab_test.sql` | pgTAP suite (39 assertions) |

## Design decisions & trade-offs

- **The harness lives in the database.** Writing it in PL/pgSQL keeps the
  project in its stated stack and lets `EXPLAIN` output be parsed as `jsonb`
  without a client library. The trade-off is that `VACUUM` cannot run inside a
  function, so the seed script vacuums once up front (enough for the Index Only
  Scan case, since creating indexes does not clear the visibility map).
- **Cases are rows, not scripts.** A new experiment is an `INSERT` with
  expected-plan regexes, which the tests pick up automatically. The harness
  `EXECUTE`s SQL stored in `lab.cases` — fine for a local lab, but it is
  dynamic SQL by design and must never be exposed to untrusted input.
- **Buffers over milliseconds in tests.** Timings vary across machines and CI
  runners; pages touched do not. Tests assert `after_buffers × 3 < before_buffers`;
  timings are reported, never asserted.
- **Parallel query disabled per case** (`SET LOCAL max_parallel_workers_per_gather = 0`).
  Real servers would use it, but it makes numbers depend on core count.
- **Net index size is recorded** for every fix because indexes are not free:
  they cost disk, cache and write amplification. Case 4 shows this sharply —
  the covering index is ~21 MB larger than the plain one, because `INCLUDE`
  indexes cannot use B-tree deduplication — for a 3× win on an already-fast query.

## Running it

Requirements: PostgreSQL 16 client tools and `make`; for tests also pgTAP and
`pg_prove`. The included Docker image provides all of them.

```bash
# Option A — Docker
make up                      # PostgreSQL 16 + pgTAP on localhost:5432
make lab                     # build DB, run all cases, regenerate FINDINGS.md
make test                    # small (SCALE=0.2) DB + pgTAP suite

# Option B — existing server (libpq env vars are honoured)
PGHOST=/tmp PGUSER=postgres make lab SCALE=1 RUNS=7
```

Explore interactively:

```sql
SELECT * FROM lab.run_case(3);              -- one experiment
SELECT * FROM lab.report;                   -- latest result per case
SELECT after_plan FROM lab.results WHERE case_id = 5 ORDER BY id DESC LIMIT 1;
```

Example output of `make run`:

```text
 id |           slug           | before_ms | after_ms | speedup | before_buffers | after_buffers | equivalent
----+--------------------------+-----------+----------+---------+----------------+---------------+-----------
  1 | unindexed-foreign-key    |     8.680 |    0.006 |  1446.7 |           2774 |             7 | t
  3 | partial-index-top-n      |    12.132 |    0.016 |   758.3 |           2774 |            52 | t
  5 | keyset-pagination        |    14.240 |    0.011 |  1294.5 |          45080 |            24 | t
  ...
```

Test output:

```text
test/lab_test.sql .. ok
All tests successful.
Files=1, Tests=39
Result: PASS
```

## Possible extensions

- Join-order and join-strategy cases (nested loop vs hash vs merge) with
  `enable_*` toggles to show the planner's alternatives.
- A stale-statistics case: bulk-load skewed data, compare estimates vs actual
  rows before and after `ANALYZE` / extended statistics (`CREATE STATISTICS`).
- Write-cost measurement: time a batch of `INSERT`s with and without each
  index to quantify the read/write trade-off.
- Capture `pg_stat_statements` to find the slow queries automatically instead
  of curating them.
- BRIN index case on an append-only, time-ordered table.
