//! Scenario tests against real files.

#![allow(clippy::unwrap_used)]

use std::fs::{self, OpenOptions};
use std::io::{Seek, SeekFrom, Write};
use std::path::{Path, PathBuf};

use bptree::{BTree, Error, MemStorage, Options};

/// A directory that is removed when the test ends.
struct TempDir(PathBuf);

impl TempDir {
    fn new(name: &str) -> Self {
        let path = std::env::temp_dir().join(format!("bptree-{}-{name}", std::process::id()));
        fs::create_dir_all(&path).unwrap();
        TempDir(path)
    }

    fn index(&self) -> PathBuf {
        self.0.join("index.db")
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn options(page_size: usize, pool_pages: usize) -> Options {
    Options {
        page_size,
        pool_pages,
    }
}

fn in_memory(page_size: usize) -> BTree {
    BTree::open_with(
        Box::new(MemStorage::default()),
        Box::new(MemStorage::default()),
        options(page_size, 64),
    )
    .unwrap()
}

/// A permutation of `0..n` for `n` a power of two.
fn scrambled(n: u32) -> impl Iterator<Item = u32> {
    (0..n).map(move |i| i.wrapping_mul(2_654_435_761) % n)
}

#[test]
fn contents_survive_reopening_with_a_tiny_pool() {
    let dir = TempDir::new("reopen");
    const N: u32 = 1 << 14;
    {
        let mut tree = BTree::open(dir.index(), options(1024, 8)).unwrap();
        for i in scrambled(N) {
            tree.insert(&i.to_be_bytes(), format!("value {i}").as_bytes())
                .unwrap();
        }
        tree.commit().unwrap();
    }
    // The page size passed for an existing index is ignored.
    let tree = BTree::open(dir.index(), options(4096, 8)).unwrap();
    let stats = tree.verify().unwrap();
    assert_eq!((stats.page_size, stats.entries), (1024, u64::from(N)));
    assert!(stats.height >= 3);
    for i in scrambled(N) {
        let value = tree.get(&i.to_be_bytes()).unwrap().unwrap();
        assert_eq!(value, format!("value {i}").into_bytes());
    }
    assert!(tree.pool_stats().evictions > 0);
}

#[test]
fn uncommitted_changes_are_lost_on_drop_and_rollback() {
    let dir = TempDir::new("rollback");
    let mut tree = BTree::open(dir.index(), Options::default()).unwrap();
    tree.insert(b"kept", b"1").unwrap();
    tree.commit().unwrap();

    tree.insert(b"kept", b"2").unwrap();
    tree.insert(b"extra", b"").unwrap();
    tree.rollback().unwrap();
    assert_eq!(tree.get(b"kept").unwrap().unwrap(), b"1");
    assert_eq!(tree.len(), 1);

    tree.remove(b"kept").unwrap();
    drop(tree);
    let tree = BTree::open(dir.index(), Options::default()).unwrap();
    assert_eq!(tree.get(b"kept").unwrap().unwrap(), b"1");
}

#[test]
fn ascending_inserts_fill_pages() {
    let mut tree = in_memory(4096);
    for i in 0..50_000u32 {
        tree.insert(&i.to_be_bytes(), &[0; 16]).unwrap();
    }
    let fill = tree.verify().unwrap().leaf_fill;
    assert!(fill > 0.95, "leaf fill is only {fill}");
}

#[test]
fn deleting_everything_frees_pages_that_are_then_reused() {
    let mut tree = in_memory(512);
    let fill = |tree: &mut BTree| {
        for i in scrambled(4096) {
            tree.insert(&i.to_be_bytes(), &[1; 20]).unwrap();
        }
        tree.verify().unwrap()
    };
    let total = |s: &bptree::TreeStats| s.leaf_pages + s.internal_pages + s.free_pages;

    let full = fill(&mut tree);
    for i in 0..4096u32 {
        tree.remove(&i.to_be_bytes()).unwrap();
    }
    let empty = tree.verify().unwrap();
    assert_eq!((empty.height, empty.leaf_pages), (1, 1));
    assert_eq!(total(&empty), total(&full));

    let refilled = fill(&mut tree);
    assert_eq!(total(&refilled), total(&full), "the file grew");
}

#[test]
fn shrinking_values_rebalances_the_tree() {
    let mut tree = in_memory(512);
    for i in 0..500u32 {
        tree.insert(&i.to_be_bytes(), &[1; 100]).unwrap();
    }
    let before = tree.verify().unwrap();
    for i in 0..500u32 {
        tree.insert(&i.to_be_bytes(), b"").unwrap();
    }
    let after = tree.verify().unwrap();
    assert_eq!(after.entries, 500);
    assert!(after.leaf_pages * 4 < before.leaf_pages);
}

#[test]
fn limits_are_enforced() {
    let mut tree = in_memory(512);
    assert_eq!((tree.max_key_len(), tree.max_entry_len()), (113, 117));
    tree.insert(&[b'k'; 113], b"1234").unwrap();
    let too_large = |result| matches!(result, Err(Error::EntryTooLarge { .. }));
    assert!(too_large(tree.insert(&[b'k'; 114], b"")));
    assert!(too_large(tree.insert(b"k", &[0; 117])));
    // A rejected entry changes nothing and needs no rollback.
    assert_eq!(tree.len(), 1);
    tree.insert(b"", b"empty keys are fine").unwrap();
    tree.commit().unwrap();

    let dir = TempDir::new("page-size");
    let result = BTree::open(dir.index(), options(1000, 8));
    assert!(matches!(result, Err(Error::InvalidPageSize(1000))));
}

#[test]
fn second_open_is_refused_while_the_first_is_alive() {
    let dir = TempDir::new("lock");
    let first = BTree::open(dir.index(), Options::default()).unwrap();
    let second = BTree::open(dir.index(), Options::default());
    assert!(matches!(second, Err(Error::Locked)));
    drop(first);
    BTree::open(dir.index(), Options::default()).unwrap();
}

fn overwrite(path: &Path, offset: u64, bytes: &[u8]) {
    let mut file = OpenOptions::new().write(true).open(path).unwrap();
    file.seek(SeekFrom::Start(offset)).unwrap();
    file.write_all(bytes).unwrap();
}

#[test]
fn corruption_is_reported_and_contained() {
    let dir = TempDir::new("corrupt");
    let mut tree = BTree::open(dir.index(), options(512, 8)).unwrap();
    for i in 0..200u32 {
        tree.insert(&i.to_be_bytes(), &[1; 20]).unwrap();
    }
    tree.commit().unwrap();
    drop(tree);

    // 16 entries fit in a leaf, so page 2, the first split's right half, holds
    // the keys from 16 on.
    overwrite(&dir.index(), 2 * 512 + 400, &[0xAA; 8]);
    let mut tree = BTree::open(dir.index(), options(512, 8)).unwrap();
    let is_corrupt = |e: &Error| matches!(e, Error::Corrupt { page: 2, .. });
    assert!(is_corrupt(&tree.get(&16u32.to_be_bytes()).unwrap_err()));
    assert!(is_corrupt(&tree.verify().unwrap_err()));
    assert!(tree.get(&0u32.to_be_bytes()).unwrap().is_some());

    // A scan ends after reporting the error instead of repeating it forever.
    let entries: Vec<_> = tree.iter().unwrap().collect();
    assert_eq!(entries.len(), 17);
    assert!(is_corrupt(entries[16].as_ref().unwrap_err()));
    drop(entries);

    // A write that fails half-way has to be rolled back explicitly.
    assert!(is_corrupt(
        &tree.insert(&17u32.to_be_bytes(), b"").unwrap_err()
    ));
    let blocked = tree.insert(&[255], b"");
    assert!(matches!(blocked, Err(Error::NeedsRollback)));
    tree.rollback().unwrap();
    tree.insert(&[255], b"").unwrap();
}

#[test]
fn foreign_files_are_left_alone() {
    let dir = TempDir::new("foreign");
    let text = "not an index\n".repeat(100);
    fs::write(dir.index(), &text).unwrap();
    let result = BTree::open(dir.index(), Options::default());
    assert!(matches!(result, Err(Error::NotAnIndex(_))));
    assert_eq!(fs::read_to_string(dir.index()).unwrap(), text);
}
