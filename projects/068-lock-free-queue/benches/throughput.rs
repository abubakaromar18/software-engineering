//! MPMC throughput: MsQueue vs. a mutex-guarded VecDeque vs. crossbeam's
//! SegQueue (a production lock-free queue with segment allocation).
//!
//! Each iteration runs `threads` producers and `threads` consumers moving
//! `ITEMS_PER_THREAD` items each, and reports elements per second.

use std::collections::VecDeque;
use std::hint::spin_loop;
use std::sync::{Barrier, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use criterion::{criterion_group, criterion_main, BenchmarkId, Criterion, Throughput};
use crossbeam_queue::SegQueue;
use ms_queue::{Handle, MsQueue};

const ITEMS_PER_THREAD: usize = 20_000;

/// Per-thread view of a queue: what each producer/consumer thread calls.
trait Worker {
    fn push(&self, v: usize);
    fn pop(&self) -> Option<usize>;
}

/// A queue under test. `worker` is called once per thread, which lets
/// `MsQueue` be measured both with and without a long-lived [`Handle`].
trait Contender: Sync + Default {
    const NAME: &'static str;
    fn worker(&self) -> impl Worker + '_;
}

/// `MsQueue` through the convenience API: claims a hazard record per call.
struct PerCall<'q>(&'q MsQueue<usize>);

impl Worker for PerCall<'_> {
    fn push(&self, v: usize) {
        self.0.push(v)
    }
    fn pop(&self) -> Option<usize> {
        self.0.pop()
    }
}

impl Contender for MsQueue<usize> {
    const NAME: &'static str = "ms_queue_per_call";
    fn worker(&self) -> impl Worker + '_ {
        PerCall(self)
    }
}

impl Worker for Handle<'_, usize> {
    fn push(&self, v: usize) {
        Handle::push(self, v)
    }
    fn pop(&self) -> Option<usize> {
        Handle::pop(self)
    }
}

/// `MsQueue` through a per-thread [`Handle`] held for the whole round.
#[derive(Default)]
struct WithHandle(MsQueue<usize>);

impl Contender for WithHandle {
    const NAME: &'static str = "ms_queue_handle";
    fn worker(&self) -> impl Worker + '_ {
        self.0.handle()
    }
}

#[derive(Default)]
struct MutexQueue(Mutex<VecDeque<usize>>);

impl Worker for &MutexQueue {
    fn push(&self, v: usize) {
        self.0.lock().unwrap().push_back(v)
    }
    fn pop(&self) -> Option<usize> {
        self.0.lock().unwrap().pop_front()
    }
}

impl Contender for MutexQueue {
    const NAME: &'static str = "mutex_vecdeque";
    fn worker(&self) -> impl Worker + '_ {
        self
    }
}

impl Worker for &SegQueue<usize> {
    fn push(&self, v: usize) {
        SegQueue::push(self, v)
    }
    fn pop(&self) -> Option<usize> {
        SegQueue::pop(self)
    }
}

impl Contender for SegQueue<usize> {
    const NAME: &'static str = "crossbeam_segqueue";
    fn worker(&self) -> impl Worker + '_ {
        self
    }
}

/// Runs one balanced producer/consumer round and returns its wall time.
fn run_round<Q: Contender>(threads: usize) -> Duration {
    let q = Q::default();
    let barrier = Barrier::new(2 * threads + 1);
    thread::scope(|s| {
        for _ in 0..threads {
            s.spawn(|| {
                let w = q.worker();
                barrier.wait();
                (0..ITEMS_PER_THREAD).for_each(|i| w.push(i));
            });
            s.spawn(|| {
                let w = q.worker();
                barrier.wait();
                let mut taken = 0;
                while taken < ITEMS_PER_THREAD {
                    match w.pop() {
                        Some(_) => taken += 1,
                        None => spin_loop(),
                    }
                }
            });
        }
        barrier.wait();
        Instant::now()
    })
    // `scope` returns only after joining every thread, so this measures the
    // full round from the moment all workers were released.
    .elapsed()
}

fn bench_contender<Q: Contender>(c: &mut Criterion, group: &str) {
    let mut g = c.benchmark_group(group);
    for threads in [1, 2, 4] {
        g.throughput(Throughput::Elements(
            (2 * threads * ITEMS_PER_THREAD) as u64,
        ));
        g.bench_with_input(BenchmarkId::new(Q::NAME, threads), &threads, |b, &t| {
            b.iter_custom(|iters| (0..iters).map(|_| run_round::<Q>(t)).sum());
        });
    }
    g.finish();
}

fn mpmc(c: &mut Criterion) {
    bench_contender::<MsQueue<usize>>(c, "mpmc");
    bench_contender::<WithHandle>(c, "mpmc");
    bench_contender::<MutexQueue>(c, "mpmc");
    bench_contender::<SegQueue<usize>>(c, "mpmc");
}

criterion_group! {
    name = benches;
    config = Criterion::default().sample_size(20).measurement_time(Duration::from_secs(3));
    targets = mpmc
}
criterion_main!(benches);
