# 063 · Architecture Decision Records

`adr` is a small, dependency-free Node.js CLI for keeping **Architecture Decision Records** (ADRs) next to the code. It creates numbered Markdown records, links them to each other, supersedes old decisions, validates the whole log and generates an index page with a Mermaid graph of how decisions relate.

The project eats its own cooking: its design decisions are recorded with the tool in [`docs/adr/`](docs/adr/), including one that was proposed and then superseded.

```text
$ adr init
Created .adr.json
Created docs/adr/0001-record-architecture-decisions.md

$ adr new --status accepted Use MySQL
Created ADR 2: docs/adr/0002-use-mysql.md

$ adr new -s 2 -l "Relates to:1:Related to" Use PostgreSQL
Created ADR 3: docs/adr/0003-use-postgresql.md

$ adr list
   1  Accepted    2026-12-25  Record architecture decisions
   2  Superseded  2026-12-25  Use MySQL
   3  Proposed    2026-12-25  Use PostgreSQL

$ adr check
OK: 3 records, no problems
```

## Why ADRs

An ADR is a short document that captures **one** significant decision: its context, the decision itself and its consequences (Michael Nygard, *Documenting Architecture Decisions*, 2011). Records are immutable in spirit: when a decision changes, you write a new record that **supersedes** the old one, so the log keeps the *why* behind the system's history. This tool makes those habits cheap enough that people actually follow them.

## Record format

Compatible with the widely used [adr-tools](https://github.com/npryce/adr-tools) layout, so existing logs work as-is:

```markdown
# 3. Use PostgreSQL

Date: 2026-12-25

## Status

Accepted

Supersedes [2. Use MySQL](0002-use-mysql.md)
Relates to [1. Record architecture decisions](0001-record-architecture-decisions.md)

## Context
...
```

The first line of the Status section is the status; following `Verb [N. Title](file)` lines are links. Everything from the next `##` heading on is the body and is never rewritten.

## Commands

| Command | What it does |
|---|---|
| `adr init [--dir <path>]` | Writes `.adr.json` and ADR 1 "Record architecture decisions" |
| `adr new <title...> [--status s] [-s n]... [-l Verb:n:Reverse]...` | New record from the template; `-s` supersedes, `-l` adds a two-way link |
| `adr link <source> <verb> <target> <reverse verb>` | Links two records, e.g. `adr link 4 Amends 3 "Amended by"` |
| `adr supersede <new> <old>` | Marks `<old>` Superseded and links both ways |
| `adr status <n> <status>` | Proposed, Accepted, Rejected or Deprecated |
| `adr list [--status s] [--json]` | Table, or JSON for scripting |
| `adr index` | Regenerates `README.md` in the ADR directory |
| `adr check` | Validates the log; exit code 1 on problems (use it in CI or a pre-commit hook) |

Exit codes: `0` success, `1` a rule was broken or `check` found problems, `2` the command line was wrong.

### Configuration

`.adr.json` is found by walking up from the current directory (like `.git`), so commands work from any subfolder:

```json
{ "directory": "docs/adr", "template": "docs/adr-template.md" }
```

Precedence: `ADR_DIR` environment variable → `.adr.json` → default `docs/adr`. The template is the body of new records; the default is [`templates/default.md`](templates/default.md).

## Architecture

```mermaid
flowchart TD
  BIN[bin/adr.js<br/>process globals only] --> CLI
  CLI[cli.js<br/>argv parsing · output · exit codes<br/>composition root] --> SVC
  CLI --> CFG[config.js<br/>.adr.json lookup]
  CLI --> IDX[indexer.js<br/>pure: records → Markdown]
  CLI --> CHK[checks.js<br/>pure: records → problems]
  SVC[service.js<br/>use cases & linking rules] --> REPO
  REPO[repository.js<br/>files ⇄ records] --> STORE([RecordStore port])
  REPO --> REC[record.js<br/>immutable model · parse · render]
  SVC --> REC
  STORE --> FS[FileStore]
  STORE --> MEM[MemoryStore<br/>tests]
```

## Software engineering concepts

- **Layered design with a ports-and-adapters seam.** `record.js` is a pure domain model; `service.js` holds the use cases; the repository maps files to records; the `RecordStore` port has a file adapter and an in-memory adapter. The service tests run entirely in memory.
- **Immutable value objects.** Records are frozen. `withStatus` and `withLink` return new values, so a record that has been loaded can never be half-changed.
- **Invariants enforced in one place.** A record can be superseded only once, never by itself and never in a cycle; `Superseded` can only be set through `supersede` so the successor is always linked; a superseded record can't be revived. `create` loads and validates every referenced record **before** writing anything, so a bad `-s 99` never leaves a half-linked file behind.
- **Idempotent commands.** Adding a link that already exists is a no-op, so re-running a command is safe.
- **Lossless round-tripping.** `parseRecord(renderRecord(r))` is identity, unknown status lines are kept as notes, and the body is preserved exactly. A tool that rewrites people's prose won't get used.
- **Validation as a list of small rules.** `checks.js` is an array of pure functions (`records → problems`): unique numbers, file names match numbers, known statuses, valid dates, links resolve, links are reciprocal, Superseded ⇔ has a successor. A new rule is one more function.
- **Testable CLI.** `run(argv, { cwd, env, stdout, stderr, clock })` receives its environment instead of reading globals; only `bin/adr.js` touches `process`. Time comes from an injected clock, so dates in tests are fixed.
- **Error taxonomy.** `UsageError` (exit 2), other `AdrError`s (exit 1) print a one-line message; anything else is a bug and keeps its stack trace.
- **Zero runtime dependencies.** `node:util` `parseArgs`, `node:fs/promises` and `node:test` cover everything.

### Trade-offs

- **Links are stored on both records** ([ADR 3](docs/adr/0003-store-every-link-on-both-records.md)). Each file reads correctly on its own, at the cost of duplication that hand edits can break; `adr check` catches that.
- **Markdown lines, not YAML front matter** ([ADR 6](docs/adr/0006-keep-metadata-in-plain-markdown-lines.md), superseding [ADR 5](docs/adr/0005-use-yaml-front-matter-for-metadata.md)). Compatible and readable, but there is no place for arbitrary structured metadata.
- **The repository re-reads the directory on each lookup.** Simple and always consistent with disk; fine for hundreds of records, wasteful for tens of thousands.
- **The index graph draws only newer → older edges.** Every relationship is stored twice, and later decisions refer back to earlier ones, so this shows each pair once without having to know which verb is the "forward" one.
- **No locking.** Two people creating ADRs at once on different branches can pick the same number; `adr check` reports duplicate numbers after the merge, which is where it would be noticed anyway.

## Build, run, test

Requires Node.js 20.10 or later. There is nothing to install or build.

```bash
cd projects/063-architecture-decision-records
npm test                       # 43 tests: model, service, checks, index, CLI end-to-end
node bin/adr.js help           # or: npm link && adr help
node bin/adr.js check          # validate this project's own decision log
```

The CLI tests run the real commands against fresh temporary directories, plus one test that spawns `bin/adr.js` as a separate process.

## Possible extensions

- `adr new --edit` to open `$EDITOR` on the new record.
- `adr index --check` that fails CI when the committed index is stale.
- A `rename` command that updates the file name and every link pointing to it.
- Custom statuses and templates per category (e.g. security decisions) in `.adr.json`.
- Export the graph to DOT or a static HTML site.
