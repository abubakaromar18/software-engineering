//! Compares the tree with `std::collections::BTreeMap` under random
//! operations, checking every structural invariant along the way.

#![allow(clippy::unwrap_used)]

use std::collections::BTreeMap;
use std::ops::Bound;

use bptree::{BTree, MemStorage, Options};
use proptest::collection::vec;
use proptest::prelude::*;

#[derive(Debug, Clone)]
enum Op {
    Insert(Vec<u8>, Vec<u8>),
    Remove(Vec<u8>),
    /// Removes the n-th key, so that deletes hit even with a sparse key space.
    RemoveNth(usize),
    Commit,
    Rollback,
}

/// The limits for 512-byte pages; see `limits_are_enforced` in `tree.rs`.
const MAX_KEY: usize = 113;
const MAX_ENTRY: usize = 117;

/// Keys that share prefixes and vary widely in length: the hard case for
/// separators, since replacing one can overflow or drain its node.
fn key() -> impl Strategy<Value = Vec<u8>> {
    prop_oneof![
        vec(0u8..4, 0..6),
        vec(prop_oneof![Just(0u8), Just(1), Just(255)], 0..=MAX_KEY),
        (0u8..3, vec(any::<u8>(), 1..3)).prop_map(|(fill, tail)| {
            let mut key = vec![fill; MAX_KEY - tail.len()];
            key.extend(tail);
            key
        }),
    ]
}

fn op() -> impl Strategy<Value = Op> {
    prop_oneof![
        10 => (key(), vec(any::<u8>(), 0..=MAX_ENTRY)).prop_map(|(key, mut value)| {
            value.truncate(MAX_ENTRY - key.len());
            Op::Insert(key, value)
        }),
        2 => key().prop_map(Op::Remove),
        8 => any::<usize>().prop_map(Op::RemoveNth),
        1 => Just(Op::Commit),
        1 => Just(Op::Rollback),
    ]
}

fn small_tree() -> BTree {
    BTree::open_with(
        Box::new(MemStorage::default()),
        Box::new(MemStorage::default()),
        Options {
            page_size: 512,
            pool_pages: 3,
        },
    )
    .unwrap()
}

type Model = BTreeMap<Vec<u8>, Vec<u8>>;

fn pairs(model: &Model) -> Vec<(Vec<u8>, Vec<u8>)> {
    model.iter().map(|(k, v)| (k.clone(), v.clone())).collect()
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(400))]

    #[test]
    fn behaves_like_a_sorted_map(ops in vec(op(), 0..400)) {
        let mut tree = small_tree();
        let mut model = Model::new();
        let mut committed = Model::new();
        for op in ops {
            match op {
                Op::Insert(key, value) => {
                    let previous = tree.insert(&key, &value).unwrap();
                    prop_assert_eq!(previous, model.insert(key, value));
                }
                Op::Remove(key) => {
                    prop_assert_eq!(tree.remove(&key).unwrap(), model.remove(&key));
                }
                Op::RemoveNth(n) => {
                    if let Some(key) = model.keys().nth(n % model.len().max(1)).cloned() {
                        prop_assert_eq!(tree.remove(&key).unwrap(), model.remove(&key));
                    }
                }
                Op::Commit => {
                    tree.commit().unwrap();
                    committed = model.clone();
                }
                Op::Rollback => {
                    tree.rollback().unwrap();
                    model = committed.clone();
                }
            }
            let check = tree.verify();
            prop_assert!(check.is_ok(), "{:?}", check);
        }
        let forward: Vec<_> = tree.iter().unwrap().map(Result::unwrap).collect();
        prop_assert_eq!(forward, pairs(&model));

        // Emptying the tree must merge it all the way back to a single leaf.
        for key in model.keys() {
            prop_assert!(tree.remove(key).unwrap().is_some());
        }
        let stats = tree.verify().unwrap();
        prop_assert_eq!((stats.height, stats.leaf_pages, stats.entries), (1, 1, 0));
    }

    #[test]
    fn ranges_match_the_model(
        entries in vec((key(), any::<u8>()), 0..150),
        start in bound(),
        end in bound(),
        directions in vec(any::<bool>(), 0..200),
    ) {
        let mut tree = small_tree();
        let mut model = Model::new();
        for (key, value) in entries {
            tree.insert(&key, &[value]).unwrap();
            model.insert(key, vec![value]);
        }
        let in_range = |key: &Vec<u8>| {
            (match &start {
                Bound::Included(b) => key >= b,
                Bound::Excluded(b) => key > b,
                Bound::Unbounded => true,
            }) && (match &end {
                Bound::Included(b) => key <= b,
                Bound::Excluded(b) => key < b,
                Bound::Unbounded => true,
            })
        };
        model.retain(|key, _| in_range(key));

        // Consume from both ends in an arbitrary interleaving.
        let mut expected = pairs(&model).into_iter();
        let mut scan = tree.range((start.clone(), end.clone())).unwrap();
        for forward in directions {
            let (actual, expected) = if forward {
                (scan.next(), expected.next())
            } else {
                (scan.next_back(), expected.next_back())
            };
            prop_assert_eq!(actual.transpose().unwrap(), expected);
        }
        let rest: Vec<_> = scan.map(Result::unwrap).collect();
        prop_assert_eq!(rest, expected.collect::<Vec<_>>());
    }

    #[test]
    fn prefix_scans_match_the_model(keys in vec(key(), 0..150), prefix in vec(0u8..4, 0..3)) {
        let mut tree = small_tree();
        for key in &keys {
            tree.insert(key, b"").unwrap();
        }
        let mut expected: Vec<_> = keys.into_iter().filter(|k| k.starts_with(&prefix)).collect();
        expected.sort();
        expected.dedup();
        let actual: Vec<_> = tree.scan_prefix(&prefix).unwrap().map(|e| e.unwrap().0).collect();
        prop_assert_eq!(actual, expected);
    }
}

fn bound() -> impl Strategy<Value = Bound<Vec<u8>>> {
    prop_oneof![
        key().prop_map(Bound::Included),
        key().prop_map(Bound::Excluded),
        Just(Bound::Unbounded),
    ]
}
