//! Ordered iteration over the linked leaves, from either end.

use std::iter::FusedIterator;
use std::ops::Bound;
use std::sync::Arc;

use crate::error::Result;
use crate::page::{Page, PageId, NO_PAGE};
use crate::tree::BTree;

/// A key with its value.
pub type Entry = (Vec<u8>, Vec<u8>);

/// A gap between two entries: just before entry `slot` of a leaf.
struct Cursor {
    id: PageId,
    /// Held so that stepping within a leaf does not go through the pool.
    leaf: Arc<Page>,
    slot: usize,
}

impl Cursor {
    fn is_at(&self, other: &Cursor) -> bool {
        self.id == other.id && self.slot == other.slot
    }

    fn entry(&self, slot: usize) -> Entry {
        (self.leaf.key(slot).into(), self.leaf.payload(slot).into())
    }
}

/// Iterator over a key range, created by [`BTree::range`].
///
/// It borrows the tree, so the compiler rules out modifying the tree during a
/// scan. After yielding an error the iterator ends.
pub struct Scan<'a> {
    tree: &'a BTree,
    /// The gaps enclosing the remaining entries; `None` once finished.
    ends: Option<(Cursor, Cursor)>,
}

pub(crate) fn range<'a>(
    tree: &'a BTree,
    start: Bound<&[u8]>,
    end: Bound<&[u8]>,
) -> Result<Scan<'a>> {
    if is_empty_range(start, end) {
        return Ok(Scan { tree, ends: None });
    }
    let front = match start {
        Bound::Unbounded => first_gap(tree)?,
        Bound::Included(key) => gap_at(tree, key, false)?,
        Bound::Excluded(key) => gap_at(tree, key, true)?,
    };
    let back = match end {
        Bound::Unbounded => last_gap(tree)?,
        Bound::Included(key) => gap_at(tree, key, true)?,
        Bound::Excluded(key) => gap_at(tree, key, false)?,
    };
    Ok(Scan {
        tree,
        ends: Some((front, back)),
    })
}

/// Ranges that cannot contain any key. They have to be caught up front since
/// their front gap could lie behind their back gap.
fn is_empty_range(start: Bound<&[u8]>, end: Bound<&[u8]>) -> bool {
    match (start, end) {
        (Bound::Included(a), Bound::Included(b)) => a > b,
        (Bound::Included(a) | Bound::Excluded(a), Bound::Included(b) | Bound::Excluded(b)) => {
            a >= b
        }
        _ => false,
    }
}

/// The gap next to where `key` is or would be.
fn gap_at(tree: &BTree, key: &[u8], after: bool) -> Result<Cursor> {
    let (id, leaf) = tree.descend(|node| node.child_index_for(key))?;
    let slot = match leaf.search(key) {
        Ok(slot) => slot + usize::from(after),
        Err(slot) => slot,
    };
    Ok(Cursor { id, leaf, slot })
}

fn first_gap(tree: &BTree) -> Result<Cursor> {
    let (id, leaf) = tree.descend(|_| 0)?;
    Ok(Cursor { id, leaf, slot: 0 })
}

fn last_gap(tree: &BTree) -> Result<Cursor> {
    let (id, leaf) = tree.descend(Page::len)?;
    let slot = leaf.len();
    Ok(Cursor { id, leaf, slot })
}

impl Scan<'_> {
    fn step_forward(&mut self) -> Result<Option<Entry>> {
        let Some((front, back)) = &mut self.ends else {
            return Ok(None);
        };
        while !front.is_at(back) {
            if front.slot < front.leaf.len() {
                let entry = front.entry(front.slot);
                front.slot += 1;
                return Ok(Some(entry));
            }
            let id = front.leaf.link_a();
            if id == NO_PAGE {
                break;
            }
            let leaf = self.tree.leaf(id)?;
            *front = Cursor { id, leaf, slot: 0 };
        }
        Ok(None)
    }

    fn step_backward(&mut self) -> Result<Option<Entry>> {
        let Some((front, back)) = &mut self.ends else {
            return Ok(None);
        };
        while !back.is_at(front) {
            if back.slot > 0 {
                back.slot -= 1;
                return Ok(Some(back.entry(back.slot)));
            }
            let id = back.leaf.link_b();
            if id == NO_PAGE {
                break;
            }
            let leaf = self.tree.leaf(id)?;
            let slot = leaf.len();
            *back = Cursor { id, leaf, slot };
        }
        Ok(None)
    }

    /// Ends the iteration after the last entry or an error.
    fn finish_unless_entry(&mut self, step: Result<Option<Entry>>) -> Option<Result<Entry>> {
        if !matches!(step, Ok(Some(_))) {
            self.ends = None;
        }
        step.transpose()
    }
}

impl Iterator for Scan<'_> {
    type Item = Result<Entry>;

    fn next(&mut self) -> Option<Self::Item> {
        let step = self.step_forward();
        self.finish_unless_entry(step)
    }
}

impl DoubleEndedIterator for Scan<'_> {
    fn next_back(&mut self) -> Option<Self::Item> {
        let step = self.step_backward();
        self.finish_unless_entry(step)
    }
}

impl FusedIterator for Scan<'_> {}
