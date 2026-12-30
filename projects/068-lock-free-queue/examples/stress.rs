//! Stress test and throughput report: runs a configurable MPMC workload on
//! `MsQueue`, verifies that every value arrived exactly once and in
//! per-producer order, and compares against a `Mutex<VecDeque>` baseline.
//!
//! ```sh
//! cargo run --release --example stress -- --producers 4 --consumers 4 --items 250000
//! ```

use std::collections::VecDeque;
use std::process::ExitCode;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Barrier, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use ms_queue::MsQueue;

#[derive(Debug, Clone, Copy)]
struct Config {
    producers: usize,
    consumers: usize,
    items: usize,
}

impl Config {
    fn from_args() -> Result<Self, String> {
        let mut cfg = Config {
            producers: 4,
            consumers: 4,
            items: 100_000,
        };
        let mut args = std::env::args().skip(1);
        while let Some(flag) = args.next() {
            let slot = match flag.as_str() {
                "--producers" => &mut cfg.producers,
                "--consumers" => &mut cfg.consumers,
                "--items" => &mut cfg.items,
                other => return Err(format!("unknown flag `{other}`")),
            };
            let raw = args.next().ok_or(format!("`{flag}` needs a value"))?;
            *slot = raw
                .parse()
                .map_err(|e| format!("bad value `{raw}` for `{flag}`: {e}"))?;
        }
        if cfg.producers == 0 || cfg.consumers == 0 {
            return Err("need at least one producer and one consumer".into());
        }
        Ok(cfg)
    }

    fn total(&self) -> usize {
        self.producers * self.items
    }
}

/// The two operations the workload needs, so both queues share one driver.
trait Queue: Sync {
    fn push(&self, v: usize);
    fn pop(&self) -> Option<usize>;
}

impl Queue for MsQueue<usize> {
    fn push(&self, v: usize) {
        MsQueue::push(self, v)
    }
    fn pop(&self) -> Option<usize> {
        MsQueue::pop(self)
    }
}

impl Queue for Mutex<VecDeque<usize>> {
    fn push(&self, v: usize) {
        self.lock().expect("poisoned").push_back(v)
    }
    fn pop(&self) -> Option<usize> {
        self.lock().expect("poisoned").pop_front()
    }
}

/// Runs the workload and returns elapsed time plus what each consumer saw.
/// Values are `producer * items + seq`, so origin and order are recoverable.
fn run(q: &impl Queue, cfg: Config) -> (Duration, Vec<Vec<usize>>) {
    let consumed = AtomicUsize::new(0);
    let barrier = Barrier::new(cfg.producers + cfg.consumers + 1);
    let mut start = Instant::now();
    let received = thread::scope(|s| {
        for p in 0..cfg.producers {
            let barrier = &barrier;
            s.spawn(move || {
                barrier.wait();
                (0..cfg.items).for_each(|seq| q.push(p * cfg.items + seq));
            });
        }
        let consumers: Vec<_> = (0..cfg.consumers)
            .map(|_| {
                let (barrier, consumed) = (&barrier, &consumed);
                s.spawn(move || {
                    let mut got = Vec::new();
                    barrier.wait();
                    while consumed.load(Ordering::Relaxed) < cfg.total() {
                        if let Some(v) = q.pop() {
                            got.push(v);
                            consumed.fetch_add(1, Ordering::Relaxed);
                        } else {
                            std::hint::spin_loop();
                        }
                    }
                    got
                })
            })
            .collect();
        barrier.wait();
        start = Instant::now();
        consumers
            .into_iter()
            .map(|c| c.join().expect("consumer panicked"))
            .collect()
    });
    (start.elapsed(), received)
}

/// Checks exactly-once delivery and per-producer FIFO order.
fn verify(received: &[Vec<usize>], cfg: Config) -> Result<(), String> {
    let mut seen = vec![false; cfg.total()];
    for got in received {
        let mut last = vec![None; cfg.producers];
        for &v in got {
            let (p, seq) = (v / cfg.items, v % cfg.items);
            if std::mem::replace(&mut seen[v], true) {
                return Err(format!("value {v} delivered twice"));
            }
            if last[p].is_some_and(|prev| prev > seq) {
                return Err(format!("producer {p} reordered at seq {seq}"));
            }
            last[p] = Some(seq);
        }
    }
    match seen.iter().position(|s| !s) {
        Some(v) => Err(format!("value {v} lost")),
        None => Ok(()),
    }
}

fn report(name: &str, elapsed: Duration, cfg: Config) {
    let mops = cfg.total() as f64 / elapsed.as_secs_f64() / 1e6;
    println!(
        "{name:<18} {:>9.1} ms  {mops:>7.2} M items/s",
        elapsed.as_secs_f64() * 1e3
    );
}

fn main() -> ExitCode {
    let cfg = match Config::from_args() {
        Ok(cfg) => cfg,
        Err(e) => {
            eprintln!("error: {e}\nusage: stress [--producers N] [--consumers N] [--items N]");
            return ExitCode::from(2);
        }
    };
    println!(
        "{} producers × {} items → {} consumers ({} items total)\n",
        cfg.producers,
        cfg.items,
        cfg.consumers,
        cfg.total()
    );

    let mut lock_free = MsQueue::new();
    let (elapsed, received) = run(&lock_free, cfg);
    if let Err(e) = verify(&received, cfg) {
        eprintln!("MsQueue FAILED verification: {e}");
        return ExitCode::FAILURE;
    }
    report("MsQueue", elapsed, cfg);

    let locked = Mutex::new(VecDeque::new());
    let (elapsed, received) = run(&locked, cfg);
    if let Err(e) = verify(&received, cfg) {
        eprintln!("Mutex<VecDeque> FAILED verification: {e}");
        return ExitCode::FAILURE;
    }
    report("Mutex<VecDeque>", elapsed, cfg);

    println!(
        "\n✓ exactly-once, per-producer FIFO verified; {} nodes awaiting reclamation",
        lock_free.retired_len()
    );
    ExitCode::SUCCESS
}
