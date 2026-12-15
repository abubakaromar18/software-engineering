//! The B+ tree: search, insert and delete.
//!
//! Both kinds of modification share one recursive descent. Each level changes
//! its node and reports to its parent what happened to it ([`Effect`]): it may
//! have split, or become underfull. Because keys vary in length, *any* change
//! can have either effect. Deleting a key can even make an ancestor split,
//! when rebalancing replaces a separator with a longer one.

use std::cell::RefCell;
use std::ffi::OsString;
use std::ops::{Bound, RangeBounds};
use std::path::Path;
use std::sync::Arc;

use crate::error::{Error, Result};
use crate::page::{self, Cell, Page, PageId, PageKind, NO_PAGE};
use crate::pager::{Pager, PoolStats};
use crate::scan::{self, Scan};
use crate::storage::{FileStorage, Storage};
use crate::verify::{self, TreeStats};

/// Settings for opening an index.
#[derive(Debug, Clone)]
pub struct Options {
    /// Page size for a new index: a power of two from 512 to 32768. An
    /// existing index keeps the size it was created with.
    pub page_size: usize,
    /// How many unmodified pages to keep in memory.
    pub pool_pages: usize,
}

impl Default for Options {
    fn default() -> Self {
        Options {
            page_size: 4096,
            pool_pages: 1024,
        }
    }
}

/// An ordered map from byte strings to byte strings, stored in a file.
///
/// Modifications are visible immediately through the same handle but reach the
/// file only on [`commit`](BTree::commit). Dropping the tree without
/// committing discards them.
pub struct BTree {
    /// Reading a page updates the buffer pool, hence the interior mutability.
    /// Borrows never outlive one pager call.
    pager: RefCell<Pager>,
}

/// What a modification did to a node, as seen by its parent.
enum Effect {
    /// Nothing the parent needs to act on.
    Contained,
    /// The node kept its lower half; the rest moved to a new right sibling.
    Split { separator: Vec<u8>, right: PageId },
    /// The node shrank below the minimum fill.
    Underfull,
}

enum Operation<'a> {
    Put(&'a [u8]),
    Delete,
}

impl BTree {
    /// Opens the index at `path`, creating it if it does not exist. The
    /// journal lives next to it with `-journal` appended to the name.
    pub fn open(path: impl AsRef<Path>, options: Options) -> Result<Self> {
        let path = path.as_ref();
        let mut journal_path = OsString::from(path);
        journal_path.push("-journal");
        // The data file is opened first because its lock guards both files.
        let data = FileStorage::open(path)?;
        let journal = FileStorage::open(Path::new(&journal_path))?;
        Self::open_with(Box::new(data), Box::new(journal), options)
    }

    /// Opens an index on arbitrary storage.
    pub fn open_with(
        data: Box<dyn Storage>,
        journal: Box<dyn Storage>,
        options: Options,
    ) -> Result<Self> {
        let pager = Pager::open(data, journal, options.page_size, options.pool_pages)?;
        Ok(BTree {
            pager: RefCell::new(pager),
        })
    }

    /// Number of entries.
    pub fn len(&self) -> u64 {
        self.pager.borrow().meta.entries
    }

    /// Whether the tree has no entries.
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// Longest key this index accepts.
    pub fn max_key_len(&self) -> usize {
        page::max_key_len(self.pager.borrow().page_size())
    }

    /// Largest combined key and value length this index accepts.
    pub fn max_entry_len(&self) -> usize {
        page::max_entry_len(self.pager.borrow().page_size())
    }

    /// Buffer pool counters.
    pub fn pool_stats(&self) -> PoolStats {
        self.pager.borrow().stats()
    }

    // --- reading ----------------------------------------------------------

    /// Looks up the value stored under `key`.
    pub fn get(&self, key: &[u8]) -> Result<Option<Vec<u8>>> {
        let (_, leaf) = self.descend(|node| node.child_index_for(key))?;
        Ok(leaf.search(key).ok().map(|slot| leaf.payload(slot).into()))
    }

    /// Iterates over all entries in key order.
    pub fn iter(&self) -> Result<Scan<'_>> {
        self.range::<[u8], _>(..)
    }

    /// Iterates over the entries whose keys lie in `range`, from either end.
    /// A range whose start lies after its end is empty.
    pub fn range<K, R>(&self, range: R) -> Result<Scan<'_>>
    where
        K: AsRef<[u8]> + ?Sized,
        R: RangeBounds<K>,
    {
        let start = range.start_bound().map(AsRef::as_ref);
        let end = range.end_bound().map(AsRef::as_ref);
        scan::range(self, start, end)
    }

    /// Iterates over the entries whose keys start with `prefix`.
    pub fn scan_prefix(&self, prefix: &[u8]) -> Result<Scan<'_>> {
        let successor = prefix_successor(prefix);
        let end = match &successor {
            Some(key) => Bound::Excluded(key.as_slice()),
            None => Bound::Unbounded,
        };
        scan::range(self, Bound::Included(prefix), end)
    }

    /// Walks the whole index, checks every structural invariant and reports
    /// its shape. Fails with [`Error::Corrupt`] at the first violation.
    pub fn verify(&self) -> Result<TreeStats> {
        verify::verify(&mut self.pager.borrow_mut())
    }

    /// Follows `choose` from the root to a leaf.
    pub(crate) fn descend(&self, choose: impl Fn(&Page) -> usize) -> Result<(PageId, Arc<Page>)> {
        let mut pager = self.pager.borrow_mut();
        let mut id = pager.meta.root;
        for _ in 1..pager.meta.height {
            let node = read_node(&mut pager, id, PageKind::Internal)?;
            id = node.child(choose(&node));
        }
        let leaf = read_node(&mut pager, id, PageKind::Leaf)?;
        Ok((id, leaf))
    }

    pub(crate) fn leaf(&self, id: PageId) -> Result<Arc<Page>> {
        read_node(&mut self.pager.borrow_mut(), id, PageKind::Leaf)
    }

    // --- writing ----------------------------------------------------------

    /// Stores `value` under `key`, returning the value it replaces.
    pub fn insert(&mut self, key: &[u8], value: &[u8]) -> Result<Option<Vec<u8>>> {
        check_size(key.len(), self.max_key_len())?;
        check_size(key.len() + value.len(), self.max_entry_len())?;
        self.modify(key, Operation::Put(value))
    }

    /// Removes `key`, returning the value it had.
    pub fn remove(&mut self, key: &[u8]) -> Result<Option<Vec<u8>>> {
        self.modify(key, Operation::Delete)
    }

    /// Makes all modifications since the last commit durable, atomically:
    /// after a crash either all of them are present or none.
    pub fn commit(&mut self) -> Result<()> {
        self.pager.get_mut().commit()
    }

    /// Discards all modifications since the last commit.
    pub fn rollback(&mut self) -> Result<()> {
        self.pager.get_mut().rollback()
    }

    fn modify(&mut self, key: &[u8], operation: Operation<'_>) -> Result<Option<Vec<u8>>> {
        let pager = self.pager.get_mut();
        pager.ensure_usable()?;
        let result = Modification {
            pager,
            key,
            operation,
            previous: None,
        }
        .run();
        if result.is_err() {
            self.pager.get_mut().require_rollback();
        }
        result
    }
}

fn check_size(size: usize, max: usize) -> Result<()> {
    if size <= max {
        Ok(())
    } else {
        Err(Error::EntryTooLarge { size, max })
    }
}

/// Reads a page and checks that it is the kind of node the caller expects.
pub(crate) fn read_node(pager: &mut Pager, id: PageId, kind: PageKind) -> Result<Arc<Page>> {
    let page = pager.read(id)?;
    if page.kind() == Some(kind) {
        Ok(page)
    } else {
        Err(Error::corrupt(id, format!("expected a {kind:?} page")))
    }
}

/// State of one insert or delete while it works its way through the tree.
struct Modification<'a> {
    pager: &'a mut Pager,
    key: &'a [u8],
    operation: Operation<'a>,
    /// The value `key` had before.
    previous: Option<Vec<u8>>,
}

impl Modification<'_> {
    fn run(mut self) -> Result<Option<Vec<u8>>> {
        let root = self.pager.meta.root;
        let height = self.pager.meta.height;
        match self.apply(root, height, true)? {
            Effect::Split { separator, right } => {
                let new_root = self.pager.allocate(PageKind::Internal)?;
                let page = self.pager.write(new_root)?;
                page.set_link_a(root);
                page.insert(0, &Cell::separator(separator, right));
                self.pager.meta.root = new_root;
                self.pager.meta.height += 1;
            }
            // The root may be arbitrarily empty, but an internal root with a
            // single child is a pointless extra level.
            Effect::Underfull if height > 1 => {
                let page = read_node(self.pager, root, PageKind::Internal)?;
                if page.len() == 0 {
                    self.pager.meta.root = page.child(0);
                    self.pager.meta.height -= 1;
                    self.pager.free(root)?;
                }
            }
            Effect::Underfull | Effect::Contained => {}
        }
        Ok(self.previous)
    }

    /// Applies the operation below `id`. `on_right_edge` says whether the node
    /// is the last one of its level.
    fn apply(&mut self, id: PageId, level: u32, on_right_edge: bool) -> Result<Effect> {
        if level == 1 {
            return self.apply_to_leaf(id, on_right_edge);
        }
        let node = read_node(self.pager, id, PageKind::Internal)?;
        let index = node.child_index_for(self.key);
        let child = node.child(index);
        let child_on_right_edge = on_right_edge && index == node.len();
        drop(node); // otherwise changing the node would have to copy it

        match self.apply(child, level - 1, child_on_right_edge)? {
            Effect::Contained => Ok(Effect::Contained),
            Effect::Split { separator, right } => {
                let cell = Cell::separator(separator, right);
                self.insert_cell(id, index, &cell, child_on_right_edge)
            }
            Effect::Underfull => self.rebalance(id, index, level - 1),
        }
    }

    fn apply_to_leaf(&mut self, id: PageId, on_right_edge: bool) -> Result<Effect> {
        let leaf = read_node(self.pager, id, PageKind::Leaf)?;
        let found = leaf.search(self.key);
        self.previous = found.ok().map(|slot| leaf.payload(slot).into());
        let appending = on_right_edge && found == Err(leaf.len());
        drop(leaf);

        match (&self.operation, found) {
            (Operation::Put(value), Ok(slot)) => {
                let cell = Cell::new(self.key, value);
                self.replace_cell(id, slot, &cell)
            }
            (Operation::Put(value), Err(slot)) => {
                let cell = Cell::new(self.key, value);
                self.pager.meta.entries += 1;
                self.insert_cell(id, slot, &cell, appending)
            }
            (Operation::Delete, Ok(slot)) => {
                self.pager.meta.entries -= 1;
                self.remove_cell(id, slot)
            }
            (Operation::Delete, Err(_)) => Ok(Effect::Contained),
        }
    }

    // --- changes to a single node -----------------------------------------

    fn insert_cell(
        &mut self,
        id: PageId,
        slot: usize,
        cell: &Cell,
        appending: bool,
    ) -> Result<Effect> {
        let page = self.pager.write(id)?;
        if page.fits(cell) {
            page.insert(slot, cell);
            return Ok(Effect::Contained);
        }
        let mut cells = page.cells();
        cells.insert(slot, cell.clone());
        self.split(id, &cells, appending)
    }

    fn remove_cell(&mut self, id: PageId, slot: usize) -> Result<Effect> {
        let page = self.pager.write(id)?;
        page.remove(slot);
        Ok(if page.is_underfull() {
            Effect::Underfull
        } else {
            Effect::Contained
        })
    }

    fn replace_cell(&mut self, id: PageId, slot: usize, cell: &Cell) -> Result<Effect> {
        let page = self.pager.write(id)?;
        let used_before = page.used();
        page.remove(slot);
        let effect = self.insert_cell(id, slot, cell, false)?;
        if matches!(effect, Effect::Split { .. }) {
            return Ok(effect);
        }
        let page = self.pager.read(id)?;
        // A node left sparse by an appending split must be allowed to fill up,
        // so only one that shrank counts as underfull.
        Ok(if page.used() < used_before && page.is_underfull() {
            Effect::Underfull
        } else {
            Effect::Contained
        })
    }

    // --- splitting --------------------------------------------------------

    /// Distributes `cells`, which do not fit in page `id`, over that page and
    /// a new right sibling.
    ///
    /// When `appending`, only the last entry moves. Keys arriving in ascending
    /// order then leave full pages behind instead of half-empty ones.
    fn split(&mut self, id: PageId, cells: &[Cell], appending: bool) -> Result<Effect> {
        let is_leaf = self.pager.read(id)?.kind() == Some(PageKind::Leaf);
        let (separator, right) = if is_leaf {
            let right = self.pager.allocate(PageKind::Leaf)?;
            let at = if appending {
                cells.len() - 1
            } else {
                leaf_split_point(cells)
            };
            self.link_leaf_after(id, right)?;
            (self.fill_leaves(id, right, cells, at)?, right)
        } else {
            let right = self.pager.allocate(PageKind::Internal)?;
            let at = if appending {
                cells.len() - 2
            } else {
                internal_split_point(cells)
            };
            (self.fill_internals(id, right, cells, at)?, right)
        };
        Ok(Effect::Split { separator, right })
    }

    /// Writes `cells[..at]` and `cells[at..]`, returning the separator.
    fn fill_leaves(
        &mut self,
        left: PageId,
        right: PageId,
        cells: &[Cell],
        at: usize,
    ) -> Result<Vec<u8>> {
        self.pager.write(left)?.set_cells(&cells[..at]);
        self.pager.write(right)?.set_cells(&cells[at..]);
        Ok(shortest_separator(&cells[at - 1].key, &cells[at].key))
    }

    /// Writes `cells[..at]` and `cells[at + 1..]`. The entry between them moves
    /// up: its child becomes the leftmost child on the right, and its key is
    /// returned as the separator.
    fn fill_internals(
        &mut self,
        left: PageId,
        right: PageId,
        cells: &[Cell],
        at: usize,
    ) -> Result<Vec<u8>> {
        let middle = &cells[at];
        self.pager.write(left)?.set_cells(&cells[..at]);
        let page = self.pager.write(right)?;
        page.set_link_a(child_of(middle));
        page.set_cells(&cells[at + 1..]);
        Ok(middle.key.clone())
    }

    fn link_leaf_after(&mut self, left: PageId, new: PageId) -> Result<()> {
        let page = self.pager.write(left)?;
        let next = page.link_a();
        page.set_link_a(new);
        let page = self.pager.write(new)?;
        page.set_link_a(next);
        page.set_link_b(left);
        if next != NO_PAGE {
            self.pager.write(next)?.set_link_b(new);
        }
        Ok(())
    }

    // --- rebalancing ------------------------------------------------------

    /// Repairs the underfull child `index` of `parent` with the help of a
    /// sibling: the two are merged if they fit in one page and otherwise share
    /// their entries evenly.
    fn rebalance(&mut self, parent: PageId, index: usize, child_level: u32) -> Result<Effect> {
        let node = read_node(self.pager, parent, PageKind::Internal)?;
        if node.len() == 0 {
            return Err(Error::corrupt(parent, "internal node has a single child"));
        }
        // Entry `slot` of the parent separates children `slot` and `slot + 1`.
        let slot = index.saturating_sub(1);
        let (left, right) = (node.child(slot), node.child(slot + 1));
        let separator = node.key(slot).to_vec();
        drop(node);

        let new_separator = if child_level == 1 {
            self.rebalance_leaves(left, right)?
        } else {
            self.rebalance_internals(left, right, separator)?
        };
        match new_separator {
            Some(key) => self.replace_cell(parent, slot, &Cell::separator(key, right)),
            None => {
                self.pager.free(right)?;
                self.remove_cell(parent, slot)
            }
        }
    }

    /// Returns the new separator, or `None` if everything moved to `left`.
    fn rebalance_leaves(&mut self, left: PageId, right: PageId) -> Result<Option<Vec<u8>>> {
        let left_page = read_node(self.pager, left, PageKind::Leaf)?;
        let right_page = read_node(self.pager, right, PageKind::Leaf)?;
        let mut cells = left_page.cells();
        cells.extend(right_page.cells());
        let next = right_page.link_a();
        let fits = left_page.used() + right_page.used() <= left_page.capacity();
        drop((left_page, right_page));

        if !fits {
            let at = leaf_split_point(&cells);
            return self.fill_leaves(left, right, &cells, at).map(Some);
        }
        let page = self.pager.write(left)?;
        page.set_cells(&cells);
        page.set_link_a(next);
        if next != NO_PAGE {
            self.pager.write(next)?.set_link_b(left);
        }
        Ok(None)
    }

    /// Like [`Self::rebalance_leaves`]. The old separator comes down between
    /// the two halves, because the right node's leftmost child has no key.
    fn rebalance_internals(
        &mut self,
        left: PageId,
        right: PageId,
        separator: Vec<u8>,
    ) -> Result<Option<Vec<u8>>> {
        let left_page = read_node(self.pager, left, PageKind::Internal)?;
        let right_page = read_node(self.pager, right, PageKind::Internal)?;
        let middle = Cell::separator(separator, right_page.child(0));
        let used = left_page.used() + middle.footprint() + right_page.used();
        let fits = used <= left_page.capacity();
        let mut cells = left_page.cells();
        cells.push(middle);
        cells.extend(right_page.cells());
        drop((left_page, right_page));

        if !fits {
            let at = internal_split_point(&cells);
            return self.fill_internals(left, right, &cells, at).map(Some);
        }
        self.pager.write(left)?.set_cells(&cells);
        Ok(None)
    }
}

fn child_of(cell: &Cell) -> PageId {
    let mut id = [0; 4];
    id.copy_from_slice(&cell.payload);
    PageId::from_le_bytes(id)
}

/// Index of the first entry that goes to the right leaf, chosen so that the
/// emptier side is as full as possible.
///
/// Because no entry exceeds a quarter page, splitting more than one page of
/// entries this way always leaves both sides at least a quarter full.
fn leaf_split_point(cells: &[Cell]) -> usize {
    best_split(cells, 1..cells.len(), |_| 0)
}

/// Like [`leaf_split_point`], but the chosen entry itself moves to the parent
/// and counts for neither side.
fn internal_split_point(cells: &[Cell]) -> usize {
    best_split(cells, 1..cells.len() - 1, Cell::footprint)
}

fn best_split(
    cells: &[Cell],
    candidates: std::ops::Range<usize>,
    promoted: impl Fn(&Cell) -> usize,
) -> usize {
    let total: usize = cells.iter().map(Cell::footprint).sum();
    let mut left = 0;
    let mut best = (0, candidates.start);
    for (index, cell) in cells.iter().enumerate() {
        if candidates.contains(&index) {
            let smaller_side = left.min(total - left - promoted(cell));
            if smaller_side > best.0 {
                best = (smaller_side, index);
            }
        }
        left += cell.footprint();
    }
    best.1
}

/// Shortest key `s` with `low < s <= high`. Storing this instead of a full key
/// in internal nodes raises their fan-out, which keeps the tree shallow.
fn shortest_separator(low: &[u8], high: &[u8]) -> Vec<u8> {
    let shared = low.iter().zip(high).take_while(|(a, b)| a == b).count();
    high[..=shared].to_vec()
}

/// Smallest key greater than every key starting with `prefix`, if any exists.
fn prefix_successor(prefix: &[u8]) -> Option<Vec<u8>> {
    let last = prefix.iter().rposition(|byte| *byte != u8::MAX)?;
    let mut key = prefix[..=last].to_vec();
    key[last] += 1;
    Some(key)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn separator_is_minimal_and_ordered() {
        let cases: [(&[u8], &[u8], &[u8]); 4] = [
            (b"apple", b"banana", b"b"),
            (b"customer:0099", b"customer:0100", b"customer:01"),
            (b"a", b"ab", b"ab"),
            (b"", b"x", b"x"),
        ];
        for (low, high, expected) in cases {
            let separator = shortest_separator(low, high);
            assert_eq!(separator, expected);
            assert!(low < separator.as_slice() && separator.as_slice() <= high);
        }
    }

    #[test]
    fn prefix_successor_handles_trailing_ff() {
        assert_eq!(prefix_successor(b"ab"), Some(b"ac".to_vec()));
        assert_eq!(prefix_successor(b"a\xFF\xFF"), Some(b"b".to_vec()));
        assert_eq!(prefix_successor(b"\xFF"), None);
        assert_eq!(prefix_successor(b""), None);
    }

    #[test]
    fn split_points_balance_bytes_not_counts() {
        let cell = |size| Cell::new(&vec![0; size], b"");
        let cells = [cell(100), cell(10), cell(10), cell(10), cell(10), cell(10)];
        assert_eq!(leaf_split_point(&cells), 1);
        let even: Vec<_> = (0..7).map(|_| cell(10)).collect();
        assert_eq!(internal_split_point(&even), 3);
    }
}
