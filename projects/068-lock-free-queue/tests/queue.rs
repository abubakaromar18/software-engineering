//! Behavioural and stress tests on real threads (std build only).
#![cfg(not(loom))]

use std::collections::HashSet;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Barrier};
use std::thread;

use ms_queue::{Handle, MsQueue};

/// Increments a shared counter when dropped, to catch leaks and double drops.
#[derive(Debug)]
struct Tracked {
    id: usize,
    drops: Arc<AtomicUsize>,
}

impl Drop for Tracked {
    fn drop(&mut self) {
        self.drops.fetch_add(1, Ordering::SeqCst);
    }
}

#[test]
fn is_send_and_sync() {
    fn assert_send_sync<T: Send + Sync>() {}
    fn assert_send<T: Send>() {}
    assert_send_sync::<MsQueue<String>>();
    assert_send::<Handle<'static, String>>();
}

#[test]
fn fifo_order_single_thread() {
    let q = MsQueue::new();
    assert!(q.is_empty());
    assert_eq!(q.pop(), None);

    for i in 0..1_000 {
        q.push(i);
    }
    assert!(!q.is_empty());
    let drained: Vec<_> = std::iter::from_fn(|| q.pop()).collect();
    assert_eq!(drained, (0..1_000).collect::<Vec<_>>());
    assert!(q.is_empty());
}

#[test]
fn interleaved_push_pop_through_handle() {
    let q = MsQueue::new();
    let h = q.handle();
    for round in 0..100 {
        h.push(round * 2);
        h.push(round * 2 + 1);
        assert_eq!(h.pop(), Some(round));
    }
    assert_eq!(h.pop(), Some(100));
    assert!(!h.is_empty());
}

#[test]
fn works_with_owned_and_zero_sized_values() {
    let q = MsQueue::new();
    q.push(String::from("hello"));
    q.push(String::from("world"));
    assert_eq!(q.pop().as_deref(), Some("hello"));

    let units = MsQueue::new();
    units.push(());
    assert_eq!(units.pop(), Some(()));
    assert_eq!(units.pop(), None);
}

#[test]
fn every_value_dropped_exactly_once() {
    let drops = Arc::new(AtomicUsize::new(0));
    let q = MsQueue::new();
    for id in 0..500 {
        q.push(Tracked {
            id,
            drops: drops.clone(),
        });
    }
    // Pop half (dropped by us), leave half in the queue (dropped by the queue).
    for expected in 0..250 {
        assert_eq!(q.pop().map(|t| t.id), Some(expected));
    }
    assert_eq!(drops.load(Ordering::SeqCst), 250);
    drop(q);
    assert_eq!(drops.load(Ordering::SeqCst), 500);
}

#[test]
fn reclamation_keeps_memory_bounded() {
    let mut q = MsQueue::new();
    {
        let h = q.handle();
        for i in 0..100_000 {
            h.push(i);
            assert_eq!(h.pop(), Some(i));
        }
    }
    // One record was used; it can hold at most one threshold's worth.
    assert!(q.retired_len() <= 64, "retired = {}", q.retired_len());
}

#[test]
fn debug_output_does_not_leak_internals() {
    let q = MsQueue::<u8>::new();
    assert_eq!(format!("{q:?}"), "MsQueue { is_empty: true, .. }");
}

/// Encodes (producer, sequence) in one integer.
const SEQ_BITS: u32 = 32;

#[test]
fn mpmc_delivers_each_value_once_preserving_per_producer_order() {
    const PRODUCERS: usize = 4;
    const CONSUMERS: usize = 4;
    const PER_PRODUCER: u64 = 50_000;
    let total = PRODUCERS * PER_PRODUCER as usize;

    let q = MsQueue::new();
    let consumed = AtomicUsize::new(0);
    let start = Barrier::new(PRODUCERS + CONSUMERS);

    let received: Vec<Vec<u64>> = thread::scope(|s| {
        for p in 0..PRODUCERS as u64 {
            let (q, start) = (&q, &start);
            s.spawn(move || {
                let h = q.handle();
                start.wait();
                for seq in 0..PER_PRODUCER {
                    h.push((p << SEQ_BITS) | seq);
                }
            });
        }
        let consumers: Vec<_> = (0..CONSUMERS)
            .map(|_| {
                let (q, start, consumed) = (&q, &start, &consumed);
                s.spawn(move || {
                    let h = q.handle();
                    let mut got = Vec::new();
                    start.wait();
                    while consumed.load(Ordering::Relaxed) < total {
                        match h.pop() {
                            Some(v) => {
                                got.push(v);
                                consumed.fetch_add(1, Ordering::Relaxed);
                            }
                            None => std::hint::spin_loop(),
                        }
                    }
                    got
                })
            })
            .collect();
        consumers.into_iter().map(|c| c.join().unwrap()).collect()
    });

    // Linearizability implies each consumer sees any one producer's values in
    // the order that producer pushed them.
    for got in &received {
        let mut last = [None::<u64>; PRODUCERS];
        for &v in got {
            let (p, seq) = ((v >> SEQ_BITS) as usize, v & ((1 << SEQ_BITS) - 1));
            assert!(
                last[p].map_or(true, |prev| prev < seq),
                "reordered: {p}/{seq}"
            );
            last[p] = Some(seq);
        }
    }
    let all: HashSet<u64> = received.iter().flatten().copied().collect();
    assert_eq!(
        received.iter().map(Vec::len).sum::<usize>(),
        total,
        "duplicates"
    );
    assert_eq!(all.len(), total, "lost values");
    assert!(q.is_empty());
}

#[test]
fn concurrent_drop_accounting_under_contention() {
    const THREADS: usize = 8;
    const OPS: usize = 20_000;
    let drops = Arc::new(AtomicUsize::new(0));
    let q = MsQueue::new();

    thread::scope(|s| {
        for t in 0..THREADS {
            let (q, drops) = (&q, &drops);
            s.spawn(move || {
                // Use the convenience API so records are claimed and released
                // constantly, exercising record reuse across threads.
                for i in 0..OPS {
                    q.push(Tracked {
                        id: t * OPS + i,
                        drops: drops.clone(),
                    });
                    if i % 2 == 0 {
                        drop(q.pop());
                    }
                }
            });
        }
    });
    let remaining = THREADS * OPS / 2;
    assert_eq!(drops.load(Ordering::SeqCst), THREADS * OPS - remaining);
    drop(q);
    assert_eq!(drops.load(Ordering::SeqCst), THREADS * OPS);
}
