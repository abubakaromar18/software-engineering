//! Crashes the simulated disk at every single write, sync and truncation of a
//! workload and checks that recovery always lands on a commit boundary.

#![allow(clippy::unwrap_used)]

mod common;

use std::collections::BTreeMap;

use bptree::{BTree, Error, Options, Result};
use common::{Rng, SimDisk};

type Model = BTreeMap<Vec<u8>, Vec<u8>>;

const TRANSACTIONS: usize = 12;
const OPERATIONS: u64 = 25;

fn options() -> Options {
    Options {
        page_size: 512,
        pool_pages: 4,
    }
}

/// The expected contents after each commit, starting with the empty index.
fn expected_states() -> Vec<Model> {
    let mut states = vec![Model::new()];
    for transaction in 0..TRANSACTIONS {
        let mut model = states[transaction].clone();
        for (key, value) in changes(transaction) {
            match value {
                Some(value) => model.insert(key, value),
                None => model.remove(&key),
            };
        }
        states.push(model);
    }
    states
}

/// Growth first, then mostly deletes, so that splits, merges and page reuse
/// are all interrupted at some point.
fn changes(transaction: usize) -> Vec<(Vec<u8>, Option<Vec<u8>>)> {
    let mut rng = Rng(transaction as u64);
    let deletes_in_ten = if transaction < TRANSACTIONS / 2 { 1 } else { 8 };
    (0..OPERATIONS)
        .map(|_| {
            let key = format!("key-{:03}", rng.below(120)).into_bytes();
            let value = vec![rng.next() as u8; rng.below(80) as usize];
            (key, (rng.below(10) >= deletes_in_ten).then_some(value))
        })
        .collect()
}

/// Runs the workload, counting acknowledged commits. `None` means that not
/// even creating the index was acknowledged.
fn run_workload(disk: &SimDisk) -> (Option<usize>, Result<()>) {
    let mut tree = match disk.open(options()) {
        Ok(tree) => tree,
        Err(e) => return (None, Err(e)),
    };
    for transaction in 0..TRANSACTIONS {
        if let Err(e) = run_transaction(&mut tree, transaction) {
            return (Some(transaction), Err(e));
        }
    }
    (Some(TRANSACTIONS), Ok(()))
}

fn run_transaction(tree: &mut BTree, transaction: usize) -> Result<()> {
    for (key, value) in changes(transaction) {
        match value {
            Some(value) => tree.insert(&key, &value)?,
            None => tree.remove(&key)?,
        };
    }
    tree.commit()
}

fn contents(tree: &BTree) -> Model {
    tree.iter().unwrap().map(Result::unwrap).collect()
}

#[test]
fn every_crash_point_recovers_to_a_commit_boundary() {
    let states = expected_states();
    let disk = SimDisk::new();
    let (commits, outcome) = run_workload(&disk);
    outcome.unwrap();
    assert_eq!(commits, Some(TRANSACTIONS));
    let total = disk.operations();
    assert!(total > 200, "workload is too small to be interesting");

    for seed in 0..8 {
        for crash_at in 0..total {
            let context = format!("seed {seed}, crash after {crash_at} operations");
            let mut rng = Rng(seed << 32 | crash_at as u64);
            let disk = SimDisk::new();
            disk.crash_after(crash_at);
            let (acknowledged, outcome) = run_workload(&disk);
            assert!(outcome.is_err(), "{context}");

            // Crash again while recovering, as often as it takes.
            let tree = loop {
                disk.restart(&mut rng);
                if rng.below(2) == 0 {
                    disk.crash_after(rng.below(6) as usize);
                }
                match disk.open(options()) {
                    Ok(tree) => break tree,
                    Err(Error::Io(_)) => continue,
                    Err(e) => panic!("{context}: {e}"),
                }
            };

            tree.verify().unwrap_or_else(|e| panic!("{context}: {e}"));
            let actual = contents(&tree);
            // Acknowledged commits must survive. The one in flight may or may
            // not have made it, but never in part.
            let last = acknowledged.unwrap_or(0);
            assert!(
                actual == states[last] || states.get(last + 1) == Some(&actual),
                "{context}: contents match neither commit {last} nor the next"
            );
        }
    }
}

#[test]
fn a_failed_commit_blocks_the_handle_until_reopened() {
    let disk = SimDisk::new();
    let mut tree = disk.open(options()).unwrap();
    tree.insert(b"a", b"1").unwrap();
    disk.crash_after(1);
    assert!(matches!(tree.commit(), Err(Error::Io(_))));
    assert!(matches!(tree.get(b"a"), Err(Error::NeedsReopen)));
    assert!(matches!(tree.insert(b"b", b""), Err(Error::NeedsReopen)));
    assert!(matches!(tree.rollback(), Err(Error::NeedsReopen)));

    drop(tree);
    disk.restart(&mut Rng(1));
    disk.open(options()).unwrap().verify().unwrap();
}
