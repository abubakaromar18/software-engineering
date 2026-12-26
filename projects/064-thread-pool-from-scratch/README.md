# 064 · Thread Pool from Scratch

A work-stealing thread pool in modern C++20, built from first principles: a
lock-free **Chase-Lev deque** per worker, a global injection queue, futures for
results, **help-while-waiting** so recursive fork/join code can't deadlock, and
a **graceful shutdown** that either drains or cancels the remaining work.
`parallel_for` and `parallel_transform_reduce` are built on top to show the
pool in use.

```cpp
workpool::ThreadPool pool({.threads = 4});

auto answer = pool.submit([](int a, int b) { return a * b; }, 6, 7);
std::cout << answer.get();                       // 42

pool.post([] { std::cout << "fire and forget\n"; });

auto sum = workpool::parallel_transform_reduce(
    pool, 0, 1'000'000, 0LL, std::plus<>{}, [](int i) { return 1LL * i * i; }, 4096);

pool.shutdown(workpool::ShutdownMode::Drain);    // also what the destructor does
```

## Features

| Feature | API |
|---|---|
| Futures with return values and exceptions | `submit(f, args...) -> std::future<R>` |
| Fire-and-forget with an error hook | `post(f)`, `ThreadPoolOptions::on_uncaught_exception` |
| Work stealing | per-worker `ChaseLevDeque`, random victim selection |
| Fork/join without deadlock | `await(future)` runs other tasks while it waits |
| Callers lending a hand | `run_pending_task()` |
| Barrier for all accepted work | `wait_idle()` |
| Graceful shutdown | `shutdown(ShutdownMode::Drain)` / `shutdown(ShutdownMode::Cancel)` |
| Scheduling statistics | `stats()`: executed and stolen per worker, cancelled, uncaught |
| Parallel algorithms | `parallel_for`, `parallel_transform_reduce` |

## Architecture

```mermaid
flowchart LR
    ext["External thread<br/>submit / post"] -->|mutex| G[(Global<br/>injection queue)]
    subgraph Pool
        direction LR
        W0["Worker 0"] --- D0[(Deque 0)]
        W1["Worker 1"] --- D1[(Deque 1)]
        W2["Worker 2"] --- D2[(Deque 2)]
    end
    W0 -->|"submit from inside a task<br/>push (bottom)"| D0
    W1 -. "steal (top)" .-> D0
    W2 -. "steal (top)" .-> D1
    G --> W0 & W1 & W2
```

A worker looks for work in this order:

1. **Its own deque, bottom end (LIFO).** The newest task is cache-hot and, in
   divide-and-conquer code, the smallest, so the owner works depth-first and
   keeps the working set small.
2. **The global queue**, where tasks from outside the pool arrive.
3. **Another worker's deque, top end (FIFO)**, starting from a random victim.
   The oldest task is usually the *largest* remaining chunk, so one steal moves
   a lot of work and steals stay rare (the demo shows a handful of steals for
   hundreds of tasks).
4. **Park** on a condition variable until new work or shutdown.

```
include/workpool/
  unique_function.hpp   move-only type-erased callable (std::move_only_function is C++23)
  chase_lev_deque.hpp   lock-free single-owner / multi-thief deque
  thread_pool.hpp       public pool API (submit, post, await, shutdown, stats)
  parallel.hpp          fork_join, parallel_for, parallel_transform_reduce
  errors.hpp            PoolStoppedError
src/thread_pool.cpp     scheduling loop, parking, shutdown
demo/main.cpp           fib + Mandelbrot benchmarks with per-worker stats
tests/                  54 GoogleTest cases
```

## Engineering concepts and design decisions

**Lock-free Chase-Lev deque.** The owner's `push`/`pop` usually touch only
`bottom` and never take a lock; thieves race with a CAS on `top`, and the owner
joins that race only for the very last element. The implementation follows the
weak-memory-model version by Lê et al. (PPoPP 2013), with one deliberate
change: the paper's stand-alone `atomic_thread_fence` calls are folded into
`seq_cst` orderings on the neighbouring loads and stores. ThreadSanitizer
doesn't model stand-alone fences and reports false races on the fence-based
version, so this form costs a little on some architectures but lets the whole
suite run clean under TSan.

**Memory reclamation by retiring.** When a deque grows, a thief may still be
reading the old ring, so the old ring is kept until the deque is destroyed
rather than freed. Capacity doubles, so what is retained is never more than the
live ring (a geometric series), with no need for hazard pointers or epochs. The
trade-off: memory from a burst stays allocated until the pool shuts down.

**Two kinds of queue.** A per-worker deque can only be pushed by its owner, so
submissions from outside the pool go to a mutex-protected global queue. That
mutex also serializes the move from `Running` to a stopping state, so an
external submission is either accepted before shutdown begins or rejected with
`PoolStoppedError`. It can never be lost.

**Counting work instead of guessing.** `in_flight_` counts tasks accepted but
not yet finished (queued plus running), and drives `wait_idle()` and drain
completion. `queued_` counts tasks sitting in queues and drives parking. Each
counter changes just after its queue operation, so it can be off by one for a
moment. A worker that sees `queued_ > 0` but finds nothing yields instead of
parking.

**No lost wake-ups, few syscalls.** A producer increments `queued_` and then
reads `sleepers_`. A worker increments `sleepers_` and then checks `queued_`.
Because both are `seq_cst`, at least one of them sees the other. The producer
touches the park mutex and calls `notify_one` only when someone is actually
asleep, so a busy pool never takes that lock.

**Help while waiting.** If each task blocked on `future.get()`, a recursive
algorithm would quickly occupy every worker with waiting and deadlock.
`await()` called on a worker keeps running queued tasks until the awaited
future is ready. The test `AwaitHelpsInsteadOfDeadlockingOnOneThread` runs
recursive `fib` on a *single* thread to prove it. The trade-off is stack depth:
a waiting task may run unrelated tasks on top of its own frame, so very deep
recursions should use a sequential cutoff, as the demo does.

**Shutdown semantics.**

| | `Drain` (default, destructor) | `Cancel` |
|---|---|---|
| New external submissions | rejected | rejected |
| Spawns from running tasks | accepted, so fork/join can finish | rejected (`PoolStoppedError` inside the task) |
| Queued tasks | all run | discarded; their futures report `broken_promise` |
| Running tasks | finish | finish (cancellation is cooperative at task boundaries) |

`shutdown()` is idempotent and safe to call from several threads at once.
Calling `shutdown()` or `wait_idle()` from one of the pool's own workers would
make the thread wait for itself, so both throw `std::logic_error` instead.

**Exception safety.** Exceptions from `submit()` tasks travel through the
future. Exceptions from `post()` tasks go to a configurable handler, and even a
throwing handler can't kill a worker. `fork_join` always waits for the forked
half before rethrowing, because that half may hold references into the
caller's stack frame. If the constructor fails partway through starting
threads, it stops and joins the threads already running before it rethrows.

**False-sharing avoidance.** `top`, `bottom` and the ring pointer each sit on
their own cache line, and so does each `Worker`, because owner and thieves
write these from different cores.

**Known trade-offs.**
- `UniqueFunction` allocates for every task (it has no small-buffer
  optimization), on top of the allocation `std::packaged_task` makes for its
  shared state. Easy to read, but not the fastest possible.
- A drain waits for *every* accepted task. A task that never returns blocks
  shutdown forever, which is the price of the drain guarantee.
- An idle worker that keeps losing steal races spins with `yield()` before it
  parks. That costs a little CPU in exchange for responsiveness.
- `await()` on a worker polls with a short `wait_for(50µs)` while there's
  nothing to help with, rather than registering a continuation.

## Build, run, test

You need CMake ≥ 3.20 and a C++20 compiler (tested with GCC 13 and Clang).
GoogleTest is found on the system or fetched automatically, pinned to v1.15.2.

```bash
make test        # Release build + 54 tests via ctest
make tsan        # the whole suite under ThreadSanitizer
make asan        # the whole suite under AddressSanitizer + UBSan
make run         # demo; pass options with ARGS="--threads 4 --fib 34 --size 2048"
```

Or with plain CMake:

```bash
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build -j
ctest --test-dir build --output-on-failure
./build/workpool_demo --threads 4
```

The test suite passes in a Release build, under TSan and under ASan/UBSan, and
over 200 back-to-back repetitions (`./build/workpool_tests --gtest_repeat=200`).
It covers deque semantics and a 200k-item owner-versus-three-thieves stress
test that checks every item is taken exactly once, futures and argument
binding, exception routing, stealing, help-while-waiting on one thread, both
shutdown modes, concurrent shutdown callers, and the parallel algorithms,
including an order-sensitive string reduction.

## Example output

From a 2-core container:

```
workpool demo with 2 worker thread(s)

[1] recursive fork/join: fib(32)
  result 2178309
  fib: sequential 3.9 ms, pool 2.1 ms, speed-up 1.88x
  worker  executed    stolen
       0       300         2
       1       310         3
  total        610         5

[2] parallel_transform_reduce: Mandelbrot 1024x1024 (uneven rows)
  total iterations 93042957
  mandelbrot: sequential 302.1 ms, pool 146.1 ms, speed-up 2.07x

[3] graceful shutdown (drain)
  accepting new work: false
  post() after shutdown -> PoolStoppedError: thread pool is shut down and no longer accepts tasks
```

Mandelbrot rows near the centre of the set cost far more than rows at the
edges, so splitting the image into equal static slices would leave one core
idle. Recursive splitting plus stealing balances the load without any tuning,
and the speed-up comes close to the core count.

## Possible extensions

- Small-buffer optimization in `UniqueFunction`, plus a pooled task allocator.
- Priorities, or per-task affinity hints that pin a task to a worker.
- Continuations (`then()`) and a `when_all`, so tasks don't need to poll in `await()`.
- Adaptive spinning before parking, tuned from steal and park statistics.
- A pool-backed C++20 coroutine scheduler (`co_await pool.schedule()`).
- A Google Benchmark suite comparing the pool with a single mutex-protected queue.
