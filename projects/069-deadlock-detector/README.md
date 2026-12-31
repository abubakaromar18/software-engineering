# 069 · Deadlock Detector

**Stack:** Java 21 (records, `Thread.ofPlatform()`, `Thread.join(Duration)`), JUnit 5 · **Level:** Intermediate · **Area:** Concurrency

Instrumented locks that know who holds them and who waits for them, a **wait-for graph** built
from a consistent snapshot of that state, and **cycle detection** (Tarjan's SCC algorithm) that
turns "my app froze" into a report like a JVM thread dump:

```
Deadlock detected (2 threads):
  "transfer-1" (id 19) holds [account-A] and waits for account-B (interruptible), held by "transfer-2"
  "transfer-2" (id 20) holds [account-B] and waits for account-A (interruptible), held by "transfer-1"
Resolving: interrupting "transfer-2"
```

It handles a deadlock in one of two ways:

| Mode | When it acts | What happens |
|---|---|---|
| `DETECT` + `Watchdog` | after the cycle forms, on the next scan | listeners get a `Deadlock`; `InterruptVictimResolver` interrupts one thread, which releases its locks and retries |
| `FAIL_FAST` | at the moment a wait *would* close a cycle | that `lock()` throws `DeadlockException` instead of blocking |

Both demos deadlock **on every run**, not just now and then: a latch or barrier forces the bad
interleaving.

## Usage

```java
LockMonitor monitor = new LockMonitor();             // or new LockMonitor(Mode.FAIL_FAST)
TrackedLock a = monitor.newLock("account-A");
TrackedLock b = monitor.newLock("account-B");

try (TrackedLock.Held first = a.acquireInterruptibly();
     TrackedLock.Held second = b.acquireInterruptibly()) {
    // critical section
}

// Passive: scan on a background thread, report, break cycles
try (Watchdog watchdog = new Watchdog(monitor, Duration.ofMillis(50),
        List.of(d -> log.warn(d.describe()), new InterruptVictimResolver(log::warn)),
        error -> log.error("listener failed", error)).start()) {
    ...
}

// Or on demand
List<Deadlock> deadlocks = new DeadlockDetector().detect(monitor);
```

## Architecture

```mermaid
flowchart LR
    subgraph lock["lock: instrumentation"]
        TL[TrackedLock<br/>wraps ReentrantLock] -->|beforeWait / acquired / released| LM[LockMonitor<br/>holds + waits, one intrinsic lock]
        LM -->|snapshot&#40;&#41;| S[Snapshot record<br/>immutable, consistent]
        LM -. FAIL_FAST .-> WC[WaitChains<br/>O&#40;chain&#41; cycle probe]
        WC --> DE[DeadlockException]
    end
    subgraph graph["graph: algorithms"]
        G[WaitForGraph&lt;T&gt;<br/>Tarjan SCC + cycle extraction]
    end
    subgraph detect["detect: policy"]
        DD[DeadlockDetector] --> D[Deadlock record<br/>participants, describe&#40;&#41;]
        W[Watchdog<br/>scheduled, de-duplicating] --> DD
        W --> L[[DeadlockListener]]
        R[InterruptVictimResolver] -.implements.-> L
    end
    S -->|waitForGraph&#40;&#41;| G
    DD --> S
```

Packages depend one way only: `detect → lock → graph`. The graph is generic and knows nothing
about threads; the lock package knows nothing about watchdogs or victims.

## Software engineering concepts

**Wait-for graphs.** Node = thread, edge `T → U` = "T waits for a lock U holds". A deadlock is
exactly a cycle. `WaitForGraph` runs Tarjan's algorithm (O(V + E)) for strongly connected
components, then pulls one simple cycle out of each cyclic component by DFS. Threads queued
*behind* a deadlock (a tail into the cycle) are edges but not participants, and are not
reported. The graph is generic so the algorithm is tested on strings, with no threads at all.

**Consistent snapshots instead of live reads.** The detector never looks at live state. All
bookkeeping is behind one monitor lock, and `snapshot()` copies it in one critical section.
Three ordering rules in `TrackedLock` keep snapshots honest:

1. a wait is recorded **before** the thread blocks,
2. ownership is recorded **after** the thread acquires,
3. a release is recorded **before** the thread unlocks.

So a recorded owner really owns the lock, and a recorded waiter is blocked or about to block.
A cycle in a snapshot is therefore a **real** deadlock (no false positives). The worst case is
seeing a deadlock one scan late.

**Out-degree ≤ 1 → cheap avoidance.** A thread waits for at most one exclusive lock, and an
exclusive lock has one owner. So in `FAIL_FAST` mode, checking whether a new wait closes a cycle
is a walk along a chain, not a graph search (`WaitChains`). The walk stops if it enters a cycle
that doesn't include the caller (someone else's deadlock), so it can't spin forever. A
hand-built `Snapshot` test covers that case.

**Identity of a deadlock.** The first version de-duplicated reports by edge set, and the
transfer demo hung: after one deadlock was resolved, the same two threads deadlocked again on the
same two locks *before the next scan*. The edges were identical, so the watchdog decided it had
already reported it. Now every wait gets a monotonically increasing `waitId`, and a deadlock's
key is its set of wait ids. The test `aFreshDeadlockOnTheSameLocksIsReportedAgain` pins this down.

**Victim selection as policy.** Like a database aborting one transaction, `InterruptVictimResolver`
interrupts the interruptible waiter holding the fewest locks (least work to undo), breaking ties
by youngest thread. A cycle of plain `lock()` waits can't be broken from outside. It is
reported as such, which is a good argument for `lockInterruptibly()` in code that might deadlock.

**Composition over inheritance.** `TrackedLock` *wraps* `ReentrantLock`, so every acquisition path
is instrumented. It deliberately doesn't implement `java.util.concurrent.locks.Lock`:
`newCondition().await()` releases the lock behind the monitor's back, which would make recorded
ownership wrong.

**Error handling.** A listener that throws goes to an error handler, and the other listeners still
run. The scheduled task catches everything, because an exception escaping
`scheduleWithFixedDelay` silently cancels all future scans. Unlock-without-hold throws
`IllegalMonitorStateException` *before* touching bookkeeping. Interrupted and timed-out waits
remove their wait record. `Held.close()` is idempotent.

**Testing concurrency without flakiness.** No test relies on sleeps to create a deadlock.
`StagedDeadlock.ring(n)` uses a latch so every thread holds lock *i* before asking for
*i + 1*, then waits until the monitor *and* `Thread.getState()` agree that they are all parked.
All waits are interruptible, so `close()` always cleans up. Every wait has a hard timeout,
so a broken test fails instead of hanging. One test checks the detector against the JVM's own
`ThreadMXBean.findDeadlockedThreads()`.

### Trade-offs

| Decision | Benefit | Cost |
|---|---|---|
| One global monitor lock for bookkeeping | Snapshots are consistent, with no false positives and no confirm-twice heuristics | Every lock/unlock takes a short shared critical section, a scalability ceiling under heavy lock traffic. Striped or lock-free bookkeeping would need epoch-based snapshots. |
| Periodic detection (`Watchdog`) | Nothing extra on the hot path beyond bookkeeping | Latency up to one interval; needs a recovery policy |
| Fail-fast avoidance | Never actually deadlocks, and the stack trace points at the culprit | A check on every contended acquire; the caller must handle `DeadlockException` and retry, which can livelock without backoff |
| Opt-in instrumentation (only `TrackedLock`) | Precise lock names, works for any code you control | Blind to `synchronized`, `ReentrantLock`s you didn't wrap, and third-party code. `ThreadMXBean` sees all of those, but gives no names and no avoidance. |
| Exclusive locks only | Out-degree ≤ 1 keeps avoidance O(chain) | Read/write locks need multi-edges. `WaitForGraph` already supports them; `WaitChains` would become a real DFS. |

## Build, run, test

Requires JDK 21.

```bash
# With Maven
mvn test
mvn package && java -jar target/deadlock-detector-1.0.0.jar transfer

# Without Maven or network (JUnit console launcher; Debian/Ubuntu: apt install junit5)
./run-tests.sh            # compiles with -Xlint:all -Werror, runs 48 tests
./run-demo.sh transfer 50
./run-demo.sh philosophers 5 20
```

> In the environment this was built in, Maven Central was unreachable, so the suite was run
> with `./run-tests.sh` (JUnit 5.10 from the distro packages): **48/48 passing**, repeated runs.
> `pom.xml` pins JUnit 5.11 for normal Maven builds.

### Example output

```
$ ./run-demo.sh transfer
Deadlock detected (2 threads):
  "transfer-1" (id 19) holds [account-A] and waits for account-B (interruptible), held by "transfer-2"
  "transfer-2" (id 20) holds [account-B] and waits for account-A (interruptible), held by "transfer-1"
Resolving: interrupting "transfer-2"
...
Done: 100 transfers, 3 deadlock(s) detected, 3 victim retries, total balance 2000

$ ./run-demo.sh philosophers
Refused philosopher-1: waiting would deadlock: "philosopher-1" -[fork-2, uninterruptible]-> "philosopher-2", "philosopher-2" -[fork-3, uninterruptible]-> "philosopher-3", ... "philosopher-0" -[fork-1, uninterruptible]-> "philosopher-1"
Done: 100 meals eaten, 1 deadlock(s) avoided
```

The first deadlock in each demo is staged, so it happens every run. Later ones in the transfer
demo happen naturally, because the code locks in argument order, and their number varies.

## Layout

```
src/main/java/dev/omar/deadlock/
  graph/   WaitForGraph            generic Tarjan SCC + cycle extraction
  lock/    TrackedLock, LockMonitor, Snapshot, WaitRecord, WaitEdge, WaitKind,
           WaitChains, DeadlockException
  detect/  DeadlockDetector, Deadlock, Watchdog, DeadlockListener, InterruptVictimResolver
  demo/    Main, TransferDemo, PhilosophersDemo, Account, Checkpoint
src/test/java/dev/omar/deadlock/   one test class per unit, plus testsupport/ (StagedDeadlock, Awaits)
```

## Possible extensions

- **Lock-order checking** (like Linux `lockdep`): record every "held A while acquiring B" pair
  in a global graph and warn on the first inversion, before any deadlock actually happens.
- **Read/write locks** with multi-edge waits, using the full graph search.
- **Wait durations** in reports (inject a `Clock`), and "suspiciously long wait" alerts for
  livelocks and starvation that aren't cycles.
- **Striped bookkeeping** with epoch snapshots, benchmarked against the single monitor.
- A **JFR event** or JMX MBean exposing current deadlocks.
