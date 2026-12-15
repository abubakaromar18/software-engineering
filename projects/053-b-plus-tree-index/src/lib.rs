//! A disk-backed B+ tree index.
//!
//! The tree maps unique byte-string keys to byte-string values, ordered
//! lexicographically, and stores both in fixed-size pages of a single file.
//! Changes are buffered in memory and become durable atomically on
//! [`BTree::commit`].
//!
//! ```
//! use bptree::{BTree, MemStorage, Options};
//!
//! # fn main() -> bptree::Result<()> {
//! let mut tree = BTree::open_with(
//!     Box::new(MemStorage::default()),
//!     Box::new(MemStorage::default()),
//!     Options::default(),
//! )?;
//! tree.insert(b"banana", b"yellow")?;
//! tree.insert(b"apple", b"red")?;
//! tree.insert(b"cherry", b"dark red")?;
//! tree.commit()?;
//!
//! assert_eq!(tree.get(b"apple")?.as_deref(), Some(&b"red"[..]));
//!
//! let keys: Vec<_> = tree
//!     .range(b"b".as_slice()..)?
//!     .map(|entry| entry.map(|(key, _)| key))
//!     .collect::<bptree::Result<_>>()?;
//! assert_eq!(keys, [b"banana".to_vec(), b"cherry".to_vec()]);
//! # Ok(())
//! # }
//! ```
//!
//! # Layers
//!
//! | Module | Responsibility |
//! |---|---|
//! | `tree`, `scan`, `verify` | B+ tree algorithms; know nothing about files |
//! | `pager` | buffer pool, page allocation, commit and rollback |
//! | `journal` | redo journal that makes a commit atomic |
//! | `page`, `meta` | byte layout of a page |
//! | `storage` | the few file operations everything else is built on |

mod checksum;
mod error;
mod journal;
mod meta;
mod page;
mod pager;
mod scan;
mod storage;
mod tree;
mod verify;

pub use error::{Error, Result};
pub use pager::PoolStats;
pub use scan::{Entry, Scan};
pub use storage::{FileStorage, MemStorage, Storage};
pub use tree::{BTree, Options};
pub use verify::TreeStats;
