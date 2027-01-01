# 070 · Parallel Map-Reduce

**Stack:** Scala 3.3 LTS, scala-parallel-collections, `scala.concurrent.Future`, MUnit · **Level:** Intermediate · **Area:** Concurrency

A small map-reduce framework that runs on one JVM, plus two real jobs built on
it: **word count** and **access-log analytics**. Each job is written once, as a
pure mapper and a monoid reducer, and runs unchanged on three interchangeable
engines:

| Engine | Label | How it parallelises |
|---|---|---|
| `SequentialEngine` | `seq` | None. It is the reference result and the benchmark baseline |
| `ParallelCollectionsEngine` | `par` | `ParVector.aggregate` on a dedicated `ForkJoinPool` (work-stealing, recursive splitting) |
| `FuturesEngine` | `futures` | Explicit split → one `Future` per slice → pairwise tree merge with `zipWith`, with cooperative cancellation and a timeout |

The test suite checks that all three engines return **identical** results at
several parallelism levels. Everything else in the project rests on that
property.

```
$ mapreduce logs --engine futures --top 5 access.log
50000 lines analysed (engine futures, parallelism 2, 614.2 ms)

Parsed requests: 49789   malformed lines: 211   5xx rate: 0.63%

Top 5 endpoints
                       requests    5xx  mean ms  max ms      bytes
---------------------  --------  -----  -------  ------  ---------
GET /                     12352  0.09%     19.9     143   74030311
GET /api/products          9850  0.60%     75.8     539  132850094
GET /api/products/:id      8993  0.57%     49.6     359   33783241
GET /static/app.js         6997  0.00%      4.6      35  837935200
GET /api/orders/:id        4989  1.18%     67.6     479    9010504
...
```

## Concepts and design decisions

**Monoids are what make the work parallel.** A reducer is a `Monoid[V]`: an
associative `combine` with an identity `empty`. Associativity means partials
from *any* partitioning, merged in *any* grouping, equal the sequential fold.
That one law lets the engines split the input however suits them.
`MonoidLawsSuite` checks identity, associativity and commutativity on random
samples for every instance. *Trade-off:* the engines also need
**commutativity**, because they fold the smaller hash map into the larger.
That rules out order-sensitive reducers such as "first value seen", in return
for cheaper merges.

**Only decomposable aggregates.** `Stats` keeps count, sum, min and max as
`Long`s and derives the mean at the end. It stores no floating-point sums,
because those are not associative and would make parallel results differ from
the sequential ones in the last few bits. It has no percentiles either: an
exact median cannot be merged from partial medians. Supporting them would need
a sketch such as t-digest, and it is left as an extension rather than
approximated quietly.

**Map-side combining (`Partial`).** Each partition folds its pairs into a
private `mutable.HashMap`, Hadoop's *combiner*. Only one entry per distinct key
is merged, not one per emitted pair. The map is never shared between threads:
ownership moves from the task that built it to the task that merges it, and
that hand-off (a fork/join join, or a future completing) provides the
happens-before edge. This is *confinement*, used here instead of locks or
concurrent maps.

**Jobs are separate from engines (strategy pattern).** `Job` is data: a name,
a mapper and a reducer. `Engine.run` is the only execution API, so the
benchmark and the tests can loop over `EngineKind.values`.

**Two styles of parallelism, compared side by side:**

- *Data-parallel* (`par`): a single `aggregate` call does the map-reduce.
  The splitter halves the `ParVector` recursively and work-stealing balances
  skewed leaves automatically. The by-name zero gives every leaf its own
  `Partial`. It is short and hard to get wrong, but offers little control over
  failures and no timeout.
- *Task-parallel* (`futures`): the map-reduce phases are explicit. It cuts
  `parallelism × chunksPerWorker` slices, where several slices per thread even
  out skew because there is no work-stealing. Each slice maps on the pool, and
  the partials merge as a balanced **tree** of `zipWith`s, so merging is
  parallel and only log₂(slices) levels deep.

**Failures are values.** `Engine.run` returns `Either[JobFailure, Map[K, V]]`.
The failure holds the job, the engine and the *root* cause, with
`ExecutionException` and `CompletionException` wrappers stripped off.

**Cooperative cancellation.** Futures cannot be interrupted. The first real
failure (a mapper exception or the job timeout) is recorded in a per-run
`AtomicReference`, and other slices check it between records and stop. The job
then reports the *original* error, not the `CancellationException`s that come
after it. `FailureHandlingSuite` checks that the job stops early and that the
timeout works.

**Pool hygiene.** Each engine owns its pool: a `ForkJoinPool(parallelism)` or
a fixed pool of named daemon threads. This honours `--parallelism` and keeps
jobs off the global pool. Engines are `AutoCloseable` and are used with
`Using.resource`. In the futures engine only slice tasks go to the pool;
merges run on `ExecutionContext.parasitic`, on the pool thread that completed
the pair. Continuations therefore never queue behind slices, and closing an
engine after a failed run cannot reject a pending merge.

**Bad input is expected.** `LogParser.parse` returns `Either` and never throws,
so a corrupt line is counted under `Dimension.Malformed` instead of failing a
large job. Numeric fields are capped at 18 digits so `toLong` cannot overflow.

**One pass over the logs, many reports.** The log job emits four keys per line
from a single `Dimension` enum (overall, status class, endpoint, hour), so each
line is parsed exactly once. Paths are normalised into routes
(`/orders/42?x=1` → `/orders/:id`, UUIDs included) to keep the key space
bounded.

**Deterministic output.** Hash-map order differs from run to run, so
`Ranking.top` breaks ties by key. It uses a bounded heap: O(m log n) instead of
sorting all m keys. Lower-casing uses `Locale.ROOT`; a test sets the JVM to
Turkish to prove `TITLE` does not become `tıtle`.

**Pure CLI parsing.** `Cli.parse` is a total function from arguments to
`Either[String, Command]`, with an exit code of 2 for usage errors and 1 for
runtime errors. `Main.run` accepts its output streams as parameters, so tests
run the whole CLI end to end.

### Architecture

```mermaid
flowchart LR
    CLI[cli.Main / Cli.parse] --> J[Job: mapper + Monoid]
    CLI --> K[EngineKind.create]
    K --> S[SequentialEngine]
    K --> P[ParallelCollectionsEngine<br/>ParVector.aggregate on ForkJoinPool]
    K --> F[FuturesEngine<br/>split → Future per slice → zipWith tree]
    S & P & F --> PA[Partial<br/>thread-confined HashMap combiner]
    PA --> R["Either[JobFailure, Map[K, V]]"]
    R --> WC[WordCount + Ranking.top]
    R --> LA[LogAnalytics.report / render]
```

```
futures engine, parallelism 2, chunksPerWorker 2

input ─┬─ slice 0 ─ Future(map+combine) ─┐
       ├─ slice 1 ─ Future(map+combine) ─┴─ zipWith(merge) ─┐
       ├─ slice 2 ─ Future(map+combine) ─┐                  ├─ zipWith(merge) ─ result
       └─ slice 3 ─ Future(map+combine) ─┴─ zipWith(merge) ─┘
                 ▲ each slice polls RunState.failed between records
```

### Layout

```
src/main/scala/mapreduce/
  Monoid.scala, Stats.scala   reducer algebra
  Job.scala                   Job + JobFailure
  Chunking.scala              balanced contiguous input splits
  Ranking.scala, Table.scala  deterministic top-N, text tables
  Benchmark.scala             warm-up + median timing + cross-engine equality check
  engine/                     Engine, EngineConfig, EngineKind, Partial, 3 engines
  wordcount/                  Tokenizer + WordCount job
  logs/                       LogEntry/LogParser/LogFormat, LogAnalytics, LogGenerator
  cli/                        Cli (pure parsing) + Main
src/test/scala/mapreduce/     44 MUnit tests in 8 suites
```

## Build, run, test

With sbt (the standard route):

```bash
cd projects/070-parallel-map-reduce
sbt test                                   # or: make test
sbt "run generate-logs target/access.log --lines 200000"
sbt "run logs --engine futures target/access.log"
sbt "run wordcount --top 10 src/main/resources/sample.txt"
sbt "run bench --lines 400000"             # or: make bench
```

Offline, with plain `scalac` and a directory of jars (no sbt and no network):

```bash
make offline-test LIB_DIR=/path/to/jars    # compiles main + tests, runs them via JUnitCore
make offline-run  LIB_DIR=/path/to/jars ARGS="bench --lines 100000"
```

`LIB_DIR` must hold `scala-parallel-collections_3`, `munit_3`, `junit` with
hamcrest, and sbt `test-interface`. `scalac` must be Scala 3.3.x.

> **How this was verified:** the build machine could not reach Maven Central,
> so sbt could not resolve dependencies. Instead, the dependency jars were
> built from their tagged GitHub sources (scala-parallel-collections 1.2.0,
> MUnit 1.0.0, JUnit 4.13.2, hamcrest 2.2), the project was compiled with
> Scala 3.3.4 `scalac`, and `make offline-test` ran all **44 tests, passing**.
> Compilation with `-deprecation -feature -Wunused:all` produced no warnings.
> The `build.sbt` targets the same published versions.

### Commands

```
mapreduce wordcount [--engine seq|par|futures] [--parallelism N] [--top N] [--keep-stopwords] FILE...
mapreduce logs      [--engine seq|par|futures] [--parallelism N] [--top N] FILE...
mapreduce generate-logs OUT [--lines N] [--seed S]
mapreduce bench [--lines N] [--parallelism N]
```

The log format is Common Log Format plus a trailing latency in milliseconds:

```
203.0.113.9 - - [31/Dec/2026:14:02:11 +0000] "GET /api/orders/42 HTTP/1.1" 200 512 37
```

The generator uses only RFC 5737 documentation IP ranges, so generated logs
never contain a real address.

### Benchmark output (2 vCPU container)

```
word count: 400000 records, parallelism 2
engine     median  speedup
-------  --------  -------
seq      527.9 ms    1.00x
par      347.4 ms    1.52x
futures  385.4 ms    1.37x

log analytics: 400000 records, parallelism 2
engine     median  speedup
-------  --------  -------
seq      888.4 ms    1.00x
par      583.1 ms    1.52x
futures  566.1 ms    1.57x
```

On two cores the ceiling is 2×. The gap is the merge phase, which runs after
the map phase finishes, plus allocation pressure from the per-record tuples.
Word count has many distinct keys and a cheap mapper, so merging is a larger
share of its time and work-stealing (`par`) wins. Log analytics has an
expensive mapper (regex and date parsing), which hides the fixed slicing of
`futures`. Every benchmark run also checks that the engines' results are
equal, and fails if they differ.

## Possible extensions

- Mergeable percentile sketches (t-digest or HDR histogram) for p50/p99 latency.
- Streaming input: read files in splits with `FileChannel` instead of
  loading every line, so memory stays bounded for inputs larger than the heap.
- A spill-to-disk shuffle for key spaces that do not fit in memory.
- A `cats-effect` or ZIO engine with real fibre cancellation instead of
  cooperative flags.
- Proper JMH benchmarks with GC profiling, and a sweep over `chunksPerWorker`.
- Property-based tests with ScalaCheck in place of the hand-rolled random loops.
