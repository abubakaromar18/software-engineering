//! Model-checked tests. Run with:
//!
//! ```sh
//! RUSTFLAGS="--cfg loom" LOOM_MAX_PREEMPTIONS=3 cargo test --release --test loom
//! ```
//!
//! Loom runs each closure under every distinct thread interleaving and every
//! outcome the C11 memory model allows for the atomics involved (bounded by
//! the preemption limit). It fails on data races on `UnsafeCell`s, deadlocks
//! and assertion failures. With loom the hazard-pointer threshold is 1, so
//! every dequeue scans and frees concurrently with the other threads.
#![cfg(loom)]

use loom::sync::Arc;
use loom::thread;

use ms_queue::MsQueue;

fn drain(q: &MsQueue<u32>) -> Vec<u32> {
    std::iter::from_fn(|| q.pop()).collect()
}

#[test]
fn concurrent_producers_lose_nothing() {
    loom::model(|| {
        let q = Arc::new(MsQueue::new());
        let workers: Vec<_> = [10u32, 20]
            .into_iter()
            .map(|base| {
                let q = q.clone();
                thread::spawn(move || {
                    q.push(base);
                    q.push(base + 1);
                })
            })
            .collect();
        workers.into_iter().for_each(|w| w.join().unwrap());

        let mut got = drain(&q);
        // Per-producer order must be preserved in the global order.
        let pos = |v| got.iter().position(|&x| x == v).unwrap();
        assert!(pos(10) < pos(11) && pos(20) < pos(21));
        got.sort_unstable();
        assert_eq!(got, [10, 11, 20, 21]);
    });
}

#[test]
fn concurrent_consumers_never_duplicate() {
    loom::model(|| {
        let q = Arc::new(MsQueue::new());
        q.push(1);
        q.push(2);
        let consumers: Vec<_> = (0..2)
            .map(|_| {
                let q = q.clone();
                thread::spawn(move || q.pop())
            })
            .collect();
        let mut got: Vec<u32> = consumers
            .into_iter()
            .map(|c| c.join().unwrap().expect("two items for two consumers"))
            .collect();
        got.sort_unstable();
        assert_eq!(got, [1, 2]);
        assert_eq!(q.pop(), None);
    });
}

#[test]
fn push_races_with_pop_on_empty_queue() {
    loom::model(|| {
        let q = Arc::new(MsQueue::new());
        let producer = {
            let q = q.clone();
            thread::spawn(move || q.push(7))
        };
        let popped = q.pop();
        producer.join().unwrap();

        // Either the pop linearised first (None, item still queued) or after.
        match popped {
            Some(v) => assert_eq!(v, 7),
            None => assert_eq!(q.pop(), Some(7)),
        }
        assert_eq!(q.pop(), None);
    });
}

#[test]
fn dequeue_reclaims_while_another_thread_reads() {
    loom::model(|| {
        let q = Arc::new(MsQueue::new());
        q.push(1);
        let consumer = {
            let q = q.clone();
            thread::spawn(move || q.pop())
        };
        // A concurrent enqueue protects `tail`, which may be the very node the
        // consumer retires and scans for at the same moment.
        q.push(2);
        let first = consumer.join().unwrap();
        assert_eq!(first, Some(1));
        assert_eq!(drain(&q), [2]);
    });
}

#[test]
fn handle_records_are_reused_exclusively() {
    loom::model(|| {
        let q = Arc::new(MsQueue::new());
        // A record released by one thread is claimed by the other; loom checks
        // that the retired list inside it is never accessed concurrently.
        let worker = {
            let q = q.clone();
            thread::spawn(move || {
                q.push(1);
                q.pop()
            })
        };
        q.push(2);
        let mine = q.pop();
        let theirs = worker.join().unwrap();
        let mut got: Vec<u32> = [mine, theirs].into_iter().flatten().collect();
        got.sort_unstable();
        assert_eq!(got, [1, 2]);
    });
}
