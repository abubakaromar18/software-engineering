# Lock-Free Queue (Michael-Scott + hazard pointers)

`ms-queue` is an unbounded, **lock-free, multi-producer multi-consumer FIFO
queue** for Rust. It implements the classic Michael-Scott algorithm (PODC
1996) and reclaims memory safely with **hazard pointers** that I wrote from
scratch, with no `crossbeam-epoch` and no garbage collector. Every atomic in
the crate goes through a swappable `sync` layer, so the same code is
**exhaustively model-checked with [loom](https://docs.rs/loom)**. Loom found
a real memory-ordering bug during development; see
[What loom caught](#what-loom-caught).

```rust
use ms_queue::MsQueue;

let q = MsQueue::new();
q.push("a");
q.push("b");
assert_eq!(q.pop(), Some("a"));

// Hot loops: hold a handle so a hazard record is claimed once, not per call.
let h = q.handle();
h.push("c");
assert_eq!(h.pop(), Some("b"));
```

## Concepts demonstrated

| Concept | Where |
|---|---|
| Lock-free progress, CAS loops, cooperative *helping* | `src/queue.rs` (`enqueue`, `dequeue`) |
| Linearization points | the `next` CAS (enqueue), the `head` CAS (dequeue) |
| Safe memory reclamation and the ABA problem | `src/hazard.rs` |
| C11/Rust memory model: acquire/release, release sequences, `SeqCst` fences | `announce`, `protect`, `scan` |
| Model checking concurrent code | `src/sync.rs` + `tests/loom.rs` |
| Making use-after-free *observable* to a model checker | `Node::alive`, `Reclaim` trait |
| Mutation testing of the verification itself | [What loom caught](#what-loom-caught) |
| False-sharing avoidance | `CachePadded` on `head` and `tail` |
| Encapsulated `unsafe`: every block has a `// SAFETY:` justification | throughout |
| Benchmarking against baselines (criterion) | `benches/throughput.rs` |

## Architecture

```mermaid
flowchart LR
  subgraph MsQueue
    H[head<br/>CachePadded] --> D[dummy] --> A[a] --> B[b] --> N((null))
    T[tail<br/>CachePadded] --> B
  end
  subgraph Domain["hazard::Domain (append-only list)"]
    R1["Record 1<br/>hazards[2] · active · retired[]"] --> R2["Record 2"] --> R3["…"]
  end
  Handle -- owns while alive --> R1
  MsQueue -- retire(old dummy) --> R1
  R1 -- "scan(): free retired ∉ ⋃ hazards" --> Free[(free)]
```

```
src/
  sync.rs     std ⇄ loom switch for atomics/UnsafeCell, CachePadded
  hazard.rs   Domain, Record, Participant (protect/announce/clear/retire/scan)
  queue.rs    MsQueue, Handle, Node (with loom-only liveness tracking)
tests/
  queue.rs    behaviour, drop accounting, bounded memory, 8-thread stress
  loom.rs     5 model-checked scenarios (run with --cfg loom)
benches/      criterion MPMC throughput vs Mutex<VecDeque> and crossbeam SegQueue
examples/     stress.rs: configurable workload with exactly-once verification
```

### The algorithm

The list always starts with a **dummy** node, so `head` and `tail` never
become null and enqueuers and dequeuers touch different ends.

* **Enqueue**: protect `tail`. If `tail.next` is non-null, `tail` is lagging,
  so *help* by advancing it and retry. Otherwise CAS `tail.next` from null to
  the new node. That CAS is the linearization point. Then *try* to swing
  `tail`; if that fails, someone already helped.
* **Dequeue**: protect `head`, read `next`, protect `next`, and re-validate
  `head`. If `head == tail` while `next` is non-null, help advance `tail`
  first (otherwise `head` could overtake `tail` and `tail` would dangle). CAS
  `head` to `next` (the linearization point). The winner moves the value out
  of `next`, which becomes the new dummy, and retires the old dummy.

Because any thread can finish another's half-done enqueue, a thread
suspended mid-operation never blocks the rest. That is the difference
between *lock-free* and merely *obstruction-free*.

### Memory reclamation

A dequeuer cannot free the old dummy right away: another thread may have
loaded that pointer a moment earlier and be about to read `next` through it.

1. **Protect**: a reader *announces* the pointer in one of its two hazard
   slots, issues `fence(SeqCst)`, and re-reads the source. If the source
   still holds the pointer, the announcement is guaranteed visible to any
   reclaimer that unlinks the node afterwards.
2. **Retire**: the CAS winner pushes the unlinked node onto its record's
   *private* retired list.
3. **Scan**: once that list reaches 64 entries, the owner does
   `fence(SeqCst)`, snapshots every hazard slot in the domain, sorts the
   snapshot, and frees each retired node not found in it.

Hazard pointers also eliminate **ABA**. A protected node cannot be freed, so
its address cannot be reused while anyone compares against it.

**Design choice: the retired list lives in the record.** A `Participant`
owns a whole `Record` (both hazard slots plus the retired list) through an
`active` flag that is acquired by CAS and released with a `Release` store.
The list therefore never needs synchronization, no thread-locals are
required (which keeps loom simple), and nodes retired by a short-lived
`q.push()` call stay in that record for the next claimant to reclaim.
Unreclaimed memory is bounded by `records × (64 + hazard slots)`.

## What loom caught

Two things happened during development that are worth recording:

1. **The first loom suite could not detect use-after-free.** Loom models
   atomics and `UnsafeCell` but not `free()`. When I injected a bug (make
   `scan` free everything and ignore hazards), all five models still passed.
   To fix that, the `Reclaim` trait lets the queue swap in an instrumented
   "free" under `cfg(loom)`: a reclaimed node is leaked and marked dead with
   a *tracked write* to a per-node `alive` cell, and every dereference
   (`Node::get`) performs a *tracked read*. Any access that races with
   reclamation, or comes after it, is now a loom error. The injected bug is
   reported immediately, and so is removing the `SeqCst` fence from
   `announce`.
2. **It then found a real bug.** Originally `announce` stored the hazard
   with `Relaxed` ordering and relied on the fence. Consider a reader that
   reads node X, clears its slot (`Release`), and then announces Y
   (`Relaxed`). A scanner whose `Acquire` load sees Y gets *no*
   happens-before edge to the reader's earlier use of X, because a later
   plain store ends the release sequence of the clear. The scanner could
   therefore free X concurrently with that read. Loom reported "Concurrent
   read and write accesses to `UnsafeCell`" in
   `handle_records_are_reused_exclusively`. The fix is that every hazard
   store is `Release` and every scan load is `Acquire`, and the fence stays
   for the store→load (Dekker) ordering, which acquire/release alone cannot
   provide.

## Build, test, run

Requires Rust 1.75+.

```sh
make test     # cargo test --release: 4 unit, 9 integration, 2 doc tests
make loom     # RUSTFLAGS="--cfg loom" LOOM_MAX_PREEMPTIONS=3 cargo test --release --test loom
make lint     # rustfmt --check + clippy -D warnings
make bench    # criterion MPMC benchmarks
make stress   # 4P/4C, 1M items, exactly-once + per-producer FIFO verification
```

The loom suite explores every interleaving within the preemption bound and
takes about 2 minutes. Under loom the reclamation threshold drops to 1, so
every dequeue scans and frees while other threads run.

One doctest is `compile_fail`: it proves that `Handle` is `!Sync`. Two
threads sharing one handle would race on its retired list.

### Example output (2 vCPU aarch64 container)

```
$ cargo run --release --example stress -- --producers 4 --consumers 4 --items 250000
4 producers × 250000 items → 4 consumers (1000000 items total)

MsQueue                164.1 ms     6.09 M items/s
Mutex<VecDeque>        143.5 ms     6.97 M items/s

✓ exactly-once, per-producer FIFO verified; 88 nodes awaiting reclamation
```

### Benchmarks (criterion, `N` producers + `N` consumers, 20k items each)

| Contender | N=1 | N=2 | N=4 |
|---|---|---|---|
| `ms_queue_per_call` | 8.1 M/s | 8.1 M/s | 9.1 M/s |
| `ms_queue_handle` | 12.0 M/s | 12.2 M/s | 12.8 M/s |
| `Mutex<VecDeque>` | 17.5 M/s | 11.3 M/s | 11.6 M/s |
| `crossbeam SegQueue` | 88 M/s | 63 M/s | 63 M/s |

These numbers come from a 2-vCPU container, which is the worst case for a
lock-free design: the threads are oversubscribed, and an uncontended
`Mutex` is very cheap. Even so:

* Holding a **`Handle` is about 40–50% faster** than per-call use, because
  it skips claiming a hazard record on every operation.
* `Mutex<VecDeque>` wins when there is little contention. The lock-free
  queue holds steady as contention grows, while the mutex degrades. This
  repeats the textbook lesson that lock-free buys *progress guarantees and
  tail latency*, not raw throughput.
* `SegQueue` is much faster because it allocates in segments of 32 slots,
  while the MS queue makes one heap allocation per item, and that
  allocation dominates. This is the main trade-off of the classic algorithm.

## Trade-offs and limitations

* **One allocation per element.** Simple and unbounded, but the allocator
  dominates the cost. Segment or array-based designs (LCRQ, `SegQueue`)
  amortize it.
* **Hazard pointers vs. epochs.** Hazard pointers bound unreclaimed memory
  even if a thread stalls forever. Epoch-based reclamation is cheaper per
  operation (no fence per protect) but lets one stalled thread block all
  reclamation.
* **Records are never freed** while the queue lives. Their number is the
  peak number of concurrent participants, which is the standard trade-off
  that keeps traversal safe without protection.
* **`is_empty` is a snapshot.** There is no `len()`: an exact count would
  need another contended atomic.
* **Loom's bound.** Loom checks every interleaving up to 3 preemptions, on
  small models of 2–3 threads. That gives strong evidence, not a proof. Loom
  also treats `SeqCst` *accesses* as `AcqRel` (fences are modeled
  precisely), which is why the algorithm relies on fences.

## Possible extensions

* A bounded variant with backpressure, or an array-based queue (Vyukov
  MPMC) for comparison.
* Node pooling (a per-record free list) to remove allocator cost.
* A pluggable `Reclaimer` trait with an epoch-based implementation, to
  compare it with hazard pointers under the same loom suite.
* Running the stress test under Miri or ThreadSanitizer on nightly. Neither
  was available in the environment where this was built.
