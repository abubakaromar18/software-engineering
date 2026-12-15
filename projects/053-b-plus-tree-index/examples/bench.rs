//! Rough throughput numbers on a real file. Run with
//! `cargo run --release --example bench [entries]`.

use std::time::{Duration, Instant};

use bptree::{BTree, Options, Result};

fn main() -> Result<()> {
    // A power of two, so that multiplying by an odd constant permutes the keys.
    let entries = std::env::args()
        .nth(1)
        .and_then(|arg| arg.parse::<u32>().ok())
        .unwrap_or(1 << 20)
        .next_power_of_two();
    let dir = std::env::temp_dir().join(format!("bptree-bench-{}", std::process::id()));
    std::fs::create_dir_all(&dir)?;
    let result = run(&dir, entries);
    std::fs::remove_dir_all(&dir)?;
    result
}

fn run(dir: &std::path::Path, entries: u32) -> Result<()> {
    println!("{entries} entries, 4-byte keys, 16-byte values, 4 KiB pages\n");
    let shuffled = |i: u32| i.wrapping_mul(2_654_435_761) % entries;

    for (order, key) in [
        ("ascending", &(|i| i) as &dyn Fn(u32) -> u32),
        ("random", &shuffled),
    ] {
        let mut tree = BTree::open(dir.join(order), Options::default())?;
        let start = Instant::now();
        for i in 0..entries {
            tree.insert(&key(i).to_be_bytes(), &[7; 16])?;
            if i % 10_000 == 9_999 {
                tree.commit()?;
            }
        }
        tree.commit()?;
        report(&format!("insert, {order}"), entries, start.elapsed());
        let stats = tree.verify()?;
        println!(
            "{:24} height {}, {} leaves, {:.0}% full",
            "",
            stats.height,
            stats.leaf_pages,
            stats.leaf_fill * 100.0
        );
    }

    for (label, pool_pages) in [("4 MiB pool", 1024), ("64 MiB pool", 16 * 1024)] {
        let options = Options {
            pool_pages,
            ..Options::default()
        };
        let tree = BTree::open(dir.join("random"), options)?;
        let start = Instant::now();
        for i in 0..entries {
            let found = tree.get(&shuffled(i).to_be_bytes())?;
            assert!(found.is_some());
        }
        report(&format!("get, {label}"), entries, start.elapsed());
        let pool = tree.pool_stats();
        let hit_rate = pool.hits as f64 / (pool.hits + pool.misses) as f64;
        println!("{:24} {:.1}% pool hits", "", hit_rate * 100.0);
    }

    let tree = BTree::open(dir.join("random"), Options::default())?;
    let start = Instant::now();
    assert_eq!(tree.iter()?.count() as u32, entries);
    report("full scan", entries, start.elapsed());
    Ok(())
}

fn report(label: &str, operations: u32, elapsed: Duration) {
    println!(
        "{label:24} {:>10.0} ops/s",
        f64::from(operations) / elapsed.as_secs_f64()
    );
}
