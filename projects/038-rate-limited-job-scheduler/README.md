# Rate-Limited Job Scheduler

A Kotlin scheduler for batch workloads whose jobs depend on each other **and** compete for
shared resources that have both a concurrency cap and a start-rate limit. Think of a nightly ETL that
pulls from a partner API (max 3 calls per 10 s), transforms on a small worker pool and loads into a
warehouse with a single writer.

Given a workload spec, it:

1. orders jobs with **topological sort** (Kahn's algorithm) and reports any cycle by name;
2. computes each job's **upward rank** and the **critical path**, a lower bound on the makespan;
3. runs an **event-driven list scheduler** on a logical clock, admitting a ready job only when every
   resource it needs has spare capacity *and* a free slot under its **sliding-window** or
   **token-bucket** rate limit;
4. turns the schedule into concrete slots ("connection #1") with **interval partitioning**;
5. checks the result with an **independent validator** and draws an ASCII Gantt chart.

## Example

`examples/etl.jobs` (excerpt):

```text
resource partner-api capacity=2 rate=3/10    # at most 3 calls started in any 10 ticks
resource worker      capacity=3
resource warehouse   capacity=1 bucket=2/4   # one writer; burst of 2 loads, then 1 per 4 ticks

job fetch-orders    duration=4 uses=partner-api
job fetch-invoices  duration=5 uses=partner-api
job clean-orders    duration=6 uses=worker      after=fetch-orders
job join-sales      duration=5 uses=worker:2    after=clean-orders,clean-customers,fetch-products
...
```

```text
$ jobscheduler compare examples/etl.jobs
lower bound (critical path): 21
critical-path  makespan 23
priority       makespan 28
fifo           makespan 28

$ jobscheduler schedule examples/etl.jobs --width 40
policy: critical-path, jobs: 12
critical path: 21 ticks (fetch-orders -> clean-orders -> join-sales -> load-sales -> daily-report -> send-digest)
makespan: 23 ticks
  partner-api: peak 2/2, limit 3 starts / 10 ticks
  warehouse: peak 1/1, limit bucket of 2, +1 every 4 ticks
  worker: peak 3/3

time: 1 column = 1 tick(s), makespan = 23
fetch-invoices  |#####..................| 0-5    partner-api#0
fetch-orders    |####...................| 0-4    partner-api#1
clean-orders    |....######.............| 4-10   worker#0
fetch-customers |....###................| 4-7    partner-api#1
reconcile       |.....########..........| 5-13   worker#1
clean-customers |.......##..............| 7-9    worker#2
fetch-products  |..........##...........| 10-12  partner-api#0
join-sales      |............#####......| 12-17  worker#0,worker#2
load-ledger     |.............##........| 13-15  warehouse#0
load-sales      |.................###...| 17-20  warehouse#0
daily-report    |....................##.| 20-22  worker#0
send-digest     |......................#| 22-23

$ jobscheduler order examples/cycle.jobs
error: dependency cycle: test -> package -> build -> test
```

The partner API allows three starts per ten ticks, so the fourth fetch must wait until tick 10.
FIFO spends those three early slots on the first three fetches in file order. That pushes
`fetch-invoices` and the long `reconcile` chain behind it to tick 10. Critical-path ordering starts the
two longest chains first and finishes in 23 ticks instead of 28, two ticks above the theoretical
bound.

## Architecture

```mermaid
flowchart LR
    spec[examples/*.jobs] --> parser[SpecParser]
    parser --> wl[Workload<br/>validated model]
    wl --> graph[DependencyGraph<br/>Kahn · ranks · critical path]
    graph --> policy[PriorityPolicy<br/>critical-path / priority / fifo]
    wl --> sched[Scheduler<br/>event-driven list scheduling]
    policy --> sched
    lim[StartLimiter<br/>SlidingWindow · TokenBucket] --> sched
    sched --> schedule[Schedule]
    schedule --> val[ScheduleValidator]
    schedule --> lanes[IntervalPartitioner]
    lanes --> gantt[GanttRenderer]
    schedule --> gantt
```

```text
src/main/kotlin/jobscheduler/
  model/    Job, Resource, RateLimit (sealed), Workload (cross-reference validation)
  graph/    DependencyGraph: topological order, cycle extraction, ranks, critical path
  limit/    StartLimiter interface + SlidingWindowLimiter, TokenBucketLimiter
  engine/   Scheduler, PriorityPolicy, Schedule, ScheduleValidator
  lanes/    IntervalPartitioner: lane assignment and peak usage
  spec/     SpecParser for the line-oriented .jobs format
  render/   GanttRenderer
  Main.kt   CLI (schedule | compare | order)
```

## Concepts demonstrated

**Topological sort with deterministic ties.** `DependencyGraph` runs Kahn's algorithm with a min-heap
keyed on declaration index rather than a FIFO queue. The same input therefore always gives the same
order, which makes schedules reproducible and tests exact. Cost is O((V+E) log V).

**Readable cycle errors.** "Graph has a cycle" doesn't help anyone fix it. When Kahn's algorithm stalls,
every leftover node has a leftover predecessor, so walking predecessors from any of them must
revisit a node. The revisited stretch is a real cycle, which is reversed and reported as
`test -> package -> build -> test`.

**Critical path and list scheduling.** Each job's *upward rank* is its duration plus the longest chain
after it, computed in one reverse-topological pass. Ordering the ready queue by rank is the classic
HLFET heuristic. The maximum rank is a lower bound on any feasible makespan, and the property tests
assert it.

**Rate limiting on a logical clock.** `StartLimiter` has two implementations:

| | Sliding-window log | Token bucket |
|---|---|---|
| Rule | ≤ N starts in any W ticks | burst B, +1 token every P ticks |
| Memory | O(N) timestamps | O(1) |
| Burst behaviour | never more than N in any window | B at once after idling, then steady |

Both answer the question the scheduler needs: "what is the earliest tick a start is allowed?" The
answer lets the engine jump straight to that tick instead of polling. `RateLimit` is a sealed value
type that acts as a *factory* for fresh limiters. That lets the validator replay the same rule
independently of the scheduler's own state.

**Event-driven simulation.** Time moves only to the next interesting tick: a job finishing, which
frees capacity and unlocks dependents, or a limiter reopening. Idle stretches cost nothing, and a
durations-in-milliseconds workload runs as fast as a durations-in-ticks one.

**Interval partitioning.** A capacity count says "2 of 3 workers busy". `IntervalPartitioner` assigns
concrete lanes by sweeping intervals by start time and reusing the lowest free lane, a min-heap greedy
that needs exactly as many lanes as the peak overlap. If the assignment succeeds, that also proves the
schedule never exceeded capacity.

**Independent verification.** `ScheduleValidator` re-derives every constraint (each job exactly once,
dependencies, sweep-line capacity check, rate-limit replay) without looking at scheduler internals.
Property tests run 300 seeded random workloads through every policy and require zero violations. The
CLI runs it as a self-check before printing.

**Engineering practice.**

- Validation is collected: `Workload` reports *all* unknown jobs, unknown resources and oversize
  demands at once, and the parser reports errors with line numbers.
- The policy is a strategy enum, and each run's mutable state lives in a private `Run` object, so a
  `Scheduler` can be reused and shared safely.
- The CLI's output streams are injected, so it can be tested in-process with exact exit codes
  (0 ok, 1 bad input, 2 bad usage).

## Design decisions and trade-offs

- **Logical time.** Ticks instead of `Instant`s make the scheduler a pure function of its input,
  which makes it easy to test and replay. Using it as a live executor would mean mapping ticks to wall
  time and treating durations as estimates (see *Extensions*).
- **Greedy backfilling.** If the highest-ranked job can't start, lower-ranked jobs that fit may still
  start. Utilisation stays high, but a job needing many units can be starved by a stream of small
  ones. Reservation-based backfilling (EASY/conservative) would fix that at the cost of complexity.
- **Non-preemptive, fixed demands.** A job holds all its resources for its whole duration. That
  matches connection pools and API calls but over-reserves for jobs that only need a resource
  briefly.
- **Rate limits count starts, per resource.** That matches how most APIs throttle (requests started),
  not concurrent in-flight work, which is what `capacity` covers. A job using two throttled resources
  consumes a slot from each.
- **List scheduling is a heuristic.** Optimal makespan under resource constraints is NP-hard. HLFET is
  usually close, here two ticks above the lower bound. It is not guaranteed optimal.
- **Tiny custom spec format.** It keeps the project free of dependencies and gives precise
  line-numbered errors. A real service would accept JSON or YAML and map it onto the same model.

## Build, run, test

Requires JDK 21.

```bash
gradle test                                          # JUnit 4 suite (36 tests)
gradle run --args="schedule examples/etl.jobs --policy critical-path --width 60"
gradle run --args="compare examples/etl.jobs"
gradle run --args="order examples/cycle.jobs"
```

No Gradle wrapper jar is committed; use any Gradle 8.x or run `gradle wrapper`.

Without network access to the Gradle plugin portal, `./run-tests.sh` compiles and runs the same suite
with the Kotlin compiler and JUnit jars that ship inside a Gradle 8.x distribution. That is how the
suite was run while building the project: `OK (36 tests)`. After running it, the CLI is available as:

```bash
java -cp "$GRADLE_HOME/lib/kotlin-stdlib-2.0.21.jar:build/manual/main" jobscheduler.MainKt compare examples/etl.jobs
```

### Spec format

```text
resource <name> capacity=<N> [rate=<starts>/<ticks> | bucket=<burst>/<ticks-per-token>]
job <id> duration=<ticks> [uses=<res>[:<units>],...] [after=<id>,...] [priority=<int>]
```

`#` starts a comment. Names may contain letters, digits, `_`, `.` and `-`.

## Possible extensions

- **Live executor:** run real coroutines against the computed plan, re-planning when actual durations
  differ from the estimates.
- **Reservation backfilling** so wide jobs can't be starved by narrow ones.
- **Resource calendars:** maintenance windows during which a resource is unavailable, handled as
  blocked intervals in the partitioner.
- **Deadlines and lateness:** an EDF policy, plus reporting jobs that miss their due tick.
- **Optimal small instances:** branch-and-bound or a CP-SAT model to measure how far HLFET is from
  optimal.
