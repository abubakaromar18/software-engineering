# 050 · Schema Migrations Tool

**Python (sqlite3) · Intermediate · Databases**

A small, dependency-free schema migration tool for SQLite, in the spirit of
Flyway, Alembic's history table and Rails migrations. Migrations are plain SQL
files with an up script and an optional down script:

```
migrations/
  0001_create_users.up.sql
  0001_create_users.down.sql
  0002_create_posts.up.sql
  0002_create_posts.down.sql
  0003_add_display_name.up.sql
  0003_add_display_name.down.sql
  0004_seed_admin.up.sql        ← no down script: irreversible on purpose
```

The tool records every applied migration, along with a SHA-256 checksum of
its up script, in a `schema_migrations` table inside the same database. It
refuses to proceed when history and files disagree, and it runs each
migration in a transaction together with its history row, so a failed
migration leaves no trace.

## Example

```console
$ schema-migrate -d app.db -m examples/migrations status
0001_create_users      pending
0002_create_posts      pending
0003_add_display_name  pending
0004_seed_admin        pending
current version: 0

$ schema-migrate -d app.db -m examples/migrations up --to 2 --dry-run
plan (dry run, nothing executed):
  ↑ 0001_create_users
  ↑ 0002_create_posts

$ schema-migrate -d app.db -m examples/migrations up
↑ 0001_create_users (0 ms)
↑ 0002_create_posts (0 ms)
↑ 0003_add_display_name (0 ms)
↑ 0004_seed_admin (0 ms)
current version: 4

$ schema-migrate -d app.db -m examples/migrations down --steps 1
error: cannot roll back irreversible migration(s) (no .down.sql): 0004_seed_admin
```

If someone edits a migration after it has been applied:

```console
$ schema-migrate -d app.db -m examples/migrations status
0001_create_users      modified      2026-12-12 18:41:38
...
$ schema-migrate -d app.db -m examples/migrations validate
error: migration history is inconsistent:
  - 0001_create_users was modified after being applied (checksum mismatch); restore the file or run 'repair' if the edit is harmless
$ echo $?
1
```

### Commands

| Command | Purpose |
|---|---|
| `status` | Every known version and its state: `applied`, `pending`, `modified`, `missing`, `out-of-order` |
| `up [--to N] [--dry-run] [--atomic] [--allow-out-of-order]` | Apply pending migrations |
| `down (--steps N \| --to N) [--dry-run] [--atomic]` | Roll back, newest first. `--to 0` rolls back everything |
| `validate` | Exit 1 if any applied migration was edited or deleted (for CI) |
| `repair` | Accept the current checksums of edited migrations without re-running SQL |
| `new NAME` | Scaffold the next `NNNN_name.up.sql` / `.down.sql` pair |

Global options are `-d/--database`, `-m/--migrations` (default `./migrations`)
and `--table` (default `schema_migrations`). The environment variables
`SCHEMA_MIGRATE_DATABASE`, `SCHEMA_MIGRATE_DIR` and `SCHEMA_MIGRATE_TABLE`
provide fallbacks. Exit codes are 0 for success, 1 when validation finds
problems, and 2 for any other error.

## Architecture

```mermaid
flowchart LR
    CLI[cli.py<br/>argparse, output, exit codes] --> CFG[config.py<br/>flags › env › defaults, connect]
    CLI --> LOAD[loader.py<br/>files → Migration objects]
    CLI --> MIG[migrator.py<br/>plan_up / plan_down / apply]
    LOAD --> SQL[sqlscript.py<br/>split statements, checksum]
    MIG --> SQL
    MIG --> HIST[history.py<br/>schema_migrations table]
    HIST --> DB[(SQLite)]
    MIG --> DB
```

| Module | Responsibility |
|---|---|
| `models.py` | Frozen value objects: `Migration`, `AppliedMigration`, `Step`, `StatusRow` |
| `sqlscript.py` | Splits a script into statements and computes normalized checksums |
| `loader.py` | Discovers and validates migration files and scaffolds new ones |
| `history.py` | Reads and writes the history table, but never controls transactions |
| `migrator.py` | Reconciles files with history, plans, and executes plans transactionally |
| `config.py` | Resolves settings and opens a correctly configured connection |
| `cli.py` | Thin shell that parses arguments, calls the migrator and prints results |

## Concepts and design decisions

- **Plan, then execute.** `plan_up` and `plan_down` only read. They return a
  list of `Step`s or raise *before anything runs*. So `--dry-run` is simply
  "print the plan". An irreversible step in the middle of a five-step
  rollback is rejected up front, instead of after three steps have already
  been undone.
- **One transaction per migration, including its history row.** Each step
  runs `BEGIN IMMEDIATE`, then the statements, then the `INSERT`/`DELETE` on
  `schema_migrations`, then `COMMIT`. SQLite DDL is transactional, so a
  failing `ALTER` also undoes the `CREATE TABLE` that ran before it in the
  same file. The schema and its recorded history can't diverge.
- **Per-step vs. atomic batches (trade-off).** By default, a failure in step
  3 keeps steps 1–2. That is easier to resume and keeps transactions short.
  `--atomic` wraps the whole plan in one transaction, which is all-or-nothing
  but holds the write lock longer.
- **`BEGIN IMMEDIATE` and `busy_timeout`.** The write lock is taken when the
  transaction starts, not at the first write. Two deploys that start at the
  same time therefore queue up instead of interleaving. A test holds the lock
  from another connection and checks that the migrator waits and then fails
  cleanly.
- **Owning transaction boundaries.** Python's `sqlite3` begins and commits
  transactions implicitly by default, and `executescript()` commits first. The
  migrator requires `isolation_level=None` (it checks this) and runs
  statements one at a time.
- **Statement splitting without a hand-written tokenizer.** Splitting on `;`
  breaks on string literals, comments and `CREATE TRIGGER … BEGIN …; END;`
  bodies. `split_statements` cuts at a semicolon only when SQLite's own
  `sqlite3.complete_statement` says the text so far is complete. Running
  statements one at a time also means an error can quote the exact statement
  that failed.
- **Checksums against drift.** An applied migration is effectively part of
  every database that ran it, so editing it afterwards is an error. The
  checksum covers a *normalized* up script: CRLF and LF line endings and
  trailing whitespace hash the same, but comments and code don't. `repair`
  is the explicit escape hatch for harmless edits, and it never re-runs SQL.
- **Out-of-order detection.** When two branches each add "migration 0005",
  one gets renumbered and can end up *below* the current version. Such a
  migration would never run in production unnoticed, so it is shown as
  `out-of-order` and refused unless `--allow-out-of-order` is passed.
- **Irreversibility is declared, not discovered.** If a migration has no
  `.down.sql` file, it can't be rolled back. This is better than an empty
  down script that "succeeds" and silently loses data.
- **Fail loudly, all at once.** The loader collects *every* naming problem
  (bad pattern, duplicate version, down without up, version 0) before
  raising. Validation likewise reports every modified or missing migration
  together.
- **Injection-safe identifiers.** The history table name can't be bound as a
  parameter, so it is checked against a strict identifier pattern before it
  is interpolated into SQL. All values are bound parameters.
- **Testability through injection.** The clock is injected, so tests assert
  exact `applied_at` values. Connections are passed in, so the whole suite
  runs against `:memory:` databases. The CLI's `main(argv, out)` is a plain
  function that the tests call directly.

### Known limitations

- Statements that SQLite refuses inside a transaction, such as `VACUUM`, can't
  be run from a migration. `PRAGMA foreign_keys` is a no-op inside one.
  Supporting them would need a per-file "no transaction" directive.
- The checksum covers the up script only. Down scripts are expected to be
  corrected as bugs in them are found.

## Build, run, test

Requires Python 3.11+. There are no runtime dependencies.

```bash
cd projects/050-schema-migrations-tool
python -m venv .venv && source .venv/bin/activate
pip install -e '.[test]'

pytest                         # 66 tests, ~0.2 s
schema-migrate -d app.db -m examples/migrations up
python -m schema_migrate --help   # works without installing, with PYTHONPATH=src
```

The tests cover statement splitting (literals, comments, triggers), checksum
normalization, every loader error, up/down/target planning, rollback on
failure in both per-step and atomic modes, an up/down round trip that
restores an identical `sqlite_master`, drift and `repair`, missing files,
out-of-order migrations, lock contention, configuration precedence, and
end-to-end CLI runs with exit codes.

## Library use

```python
from pathlib import Path
from schema_migrate import Migrator, load_migrations
from schema_migrate.config import connect

conn = connect("app.db")
migrator = Migrator(conn, load_migrations(Path("migrations")))
migrator.apply(migrator.plan_up())
```

## Possible extensions

- A `-- schema-migrate: no-transaction` header for `VACUUM` and similar statements.
- Repeatable migrations (views, triggers) that re-run whenever their checksum changes.
- A `baseline` command that adopts an existing database at a given version.
- Postgres support behind a small `Dialect` interface. Its transactional DDL and
  advisory locks map closely onto the current design.
- Dumping the schema after each `up` (`schema.sql`) so reviewers can see the net effect.
