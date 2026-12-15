//! Slotted page layout shared by leaf, internal and free pages.
//!
//! ```text
//! 0      4      5   6       8            10         12       16       20
//! +------+------+---+-------+------------+----------+--------+--------+
//! | crc  | kind | - | count | heap_start | garbage  | link_a | link_b |
//! +------+------+---+-------+------------+----------+--------+--------+
//! | slot 0 | slot 1 | ... ->      free space      <- ... cell | cell |
//! +-------------------------------------------------------------------+
//! ```
//!
//! Slots are `u16` offsets kept in key order; cells are written from the end
//! of the page towards the front. Inserting therefore shifts two-byte slots
//! instead of whole entries. A cell is `key_len: u16, payload_len: u16, key,
//! payload`. The payload is the value in a leaf and a child page id in an
//! internal node. All integers are little endian.
//!
//! | kind | `link_a` | `link_b` |
//! |---|---|---|
//! | leaf | next leaf | previous leaf |
//! | internal | leftmost child | unused |
//! | free | next free page | unused |

use std::cmp::Ordering;

use crate::checksum::Crc32;
use crate::error::{Error, Result};

/// Index of a page within the file. Page 0 holds the metadata, so 0 doubles as
/// the null link.
pub(crate) type PageId = u32;

/// The null link.
pub(crate) const NO_PAGE: PageId = 0;

pub(crate) const MIN_PAGE_SIZE: usize = 512;
/// Keeps every in-page offset, including one past the end, within a `u16`.
pub(crate) const MAX_PAGE_SIZE: usize = 32 * 1024;

const CRC_END: usize = 4;
const KIND: usize = 4;
const COUNT: usize = 6;
const HEAP_START: usize = 8;
const GARBAGE: usize = 10;
const LINK_A: usize = 12;
const LINK_B: usize = 16;
const HEADER: usize = 20;

const SLOT: usize = 2;
const CELL_HEADER: usize = 4;
const CHILD: usize = 4;

/// Every entry may use at most 1/4 of a page. This is what guarantees that any
/// overfull node can be split into two halves that each fit and are each at
/// least a quarter full.
const MIN_ENTRIES_PER_PAGE: usize = 4;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum PageKind {
    Meta = 1,
    Leaf = 2,
    Internal = 3,
    Free = 4,
}

/// An owned copy of one entry, used while redistributing entries.
#[derive(Debug, Clone)]
pub(crate) struct Cell {
    pub(crate) key: Vec<u8>,
    pub(crate) payload: Vec<u8>,
}

impl Cell {
    pub(crate) fn new(key: &[u8], payload: &[u8]) -> Self {
        Cell {
            key: key.to_vec(),
            payload: payload.to_vec(),
        }
    }

    /// An internal-node entry: `child` holds the keys `>= separator`.
    pub(crate) fn separator(key: Vec<u8>, child: PageId) -> Self {
        Cell {
            key,
            payload: child.to_le_bytes().to_vec(),
        }
    }

    /// Page bytes consumed by this entry, including its slot.
    pub(crate) fn footprint(&self) -> usize {
        footprint(self.key.len(), self.payload.len())
    }
}

fn footprint(key_len: usize, payload_len: usize) -> usize {
    SLOT + CELL_HEADER + key_len + payload_len
}

/// Bytes available for entries in a page of `page_size` bytes.
pub(crate) fn capacity(page_size: usize) -> usize {
    page_size - HEADER
}

/// Largest key that still fits an internal node under the 1/4-page rule.
pub(crate) fn max_key_len(page_size: usize) -> usize {
    capacity(page_size) / MIN_ENTRIES_PER_PAGE - footprint(0, CHILD)
}

/// Largest `key.len() + value.len()` accepted in a leaf.
pub(crate) fn max_entry_len(page_size: usize) -> usize {
    capacity(page_size) / MIN_ENTRIES_PER_PAGE - footprint(0, 0)
}

/// One page worth of bytes plus typed access to them.
#[derive(Debug, Clone)]
pub(crate) struct Page {
    buf: Box<[u8]>,
}

impl Page {
    pub(crate) fn new(page_size: usize, kind: PageKind) -> Self {
        let mut page = Page {
            buf: vec![0; page_size].into_boxed_slice(),
        };
        page.reset(kind);
        page
    }

    /// Wraps bytes read from disk after checking that they are safe to use:
    /// the checksum matches and no offset points outside the page.
    pub(crate) fn from_disk(id: PageId, buf: Box<[u8]>) -> Result<Self> {
        let page = Page { buf };
        if page.u32_at(0) != page.compute_crc(id) {
            return Err(Error::corrupt(id, "checksum mismatch"));
        }
        page.check_layout()
            .map_err(|reason| Error::corrupt(id, reason))?;
        Ok(page)
    }

    /// Stamps the checksum and returns the bytes to write.
    pub(crate) fn seal(&mut self, id: PageId) -> &[u8] {
        let crc = self.compute_crc(id);
        self.put_u32(0, crc);
        &self.buf
    }

    /// The page id is mixed in so that a page written to, or read from, the
    /// wrong offset is also detected.
    fn compute_crc(&self, id: PageId) -> u32 {
        Crc32::new()
            .update(&id.to_le_bytes())
            .update(&self.buf[CRC_END..])
            .finish()
    }

    fn check_layout(&self) -> std::result::Result<(), &'static str> {
        let kind = self.kind().ok_or("unknown page kind")?;
        if !matches!(kind, PageKind::Leaf | PageKind::Internal) {
            return Ok(());
        }
        let heap_start = self.heap_start();
        if HEADER + self.len() * SLOT > heap_start || heap_start > self.buf.len() {
            return Err("slot array overlaps the cell heap");
        }
        let mut live = 0;
        for slot in 0..self.len() {
            let at = self.slot(slot);
            if at < heap_start || at + CELL_HEADER > self.buf.len() {
                return Err("slot points outside the cell heap");
            }
            let size = self.cell_size(at);
            if at + size > self.buf.len() {
                return Err("cell extends past the end of the page");
            }
            if kind == PageKind::Internal && self.u16_at(at + 2) != CHILD {
                return Err("internal cell does not hold a child pointer");
            }
            live += size;
        }
        if live + self.garbage() != self.buf.len() - heap_start {
            return Err("cell heap accounting is wrong");
        }
        Ok(())
    }

    // --- raw field access -------------------------------------------------

    pub(crate) fn u32_at(&self, at: usize) -> u32 {
        let mut bytes = [0; 4];
        bytes.copy_from_slice(&self.buf[at..at + 4]);
        u32::from_le_bytes(bytes)
    }

    pub(crate) fn put_u32(&mut self, at: usize, value: u32) {
        self.buf[at..at + 4].copy_from_slice(&value.to_le_bytes());
    }

    pub(crate) fn bytes(&self) -> &[u8] {
        &self.buf
    }

    pub(crate) fn bytes_mut(&mut self) -> &mut [u8] {
        &mut self.buf
    }

    fn u16_at(&self, at: usize) -> usize {
        usize::from(u16::from_le_bytes([self.buf[at], self.buf[at + 1]]))
    }

    fn put_u16(&mut self, at: usize, value: usize) {
        debug_assert!(value <= usize::from(u16::MAX));
        self.buf[at..at + 2].copy_from_slice(&(value as u16).to_le_bytes());
    }

    // --- header -----------------------------------------------------------

    pub(crate) fn kind(&self) -> Option<PageKind> {
        [
            PageKind::Meta,
            PageKind::Leaf,
            PageKind::Internal,
            PageKind::Free,
        ]
        .into_iter()
        .find(|kind| *kind as u8 == self.buf[KIND])
    }

    /// Number of entries. An internal node has one more child than entries.
    pub(crate) fn len(&self) -> usize {
        self.u16_at(COUNT)
    }

    pub(crate) fn link_a(&self) -> PageId {
        self.u32_at(LINK_A)
    }

    pub(crate) fn set_link_a(&mut self, id: PageId) {
        self.put_u32(LINK_A, id);
    }

    pub(crate) fn link_b(&self) -> PageId {
        self.u32_at(LINK_B)
    }

    pub(crate) fn set_link_b(&mut self, id: PageId) {
        self.put_u32(LINK_B, id);
    }

    fn heap_start(&self) -> usize {
        self.u16_at(HEAP_START)
    }

    /// Heap bytes left behind by removed cells.
    fn garbage(&self) -> usize {
        self.u16_at(GARBAGE)
    }

    // --- space accounting -------------------------------------------------

    /// Bytes occupied by live entries, including their slots.
    pub(crate) fn used(&self) -> usize {
        self.buf.len() - self.heap_start() - self.garbage() + self.len() * SLOT
    }

    pub(crate) fn capacity(&self) -> usize {
        capacity(self.buf.len())
    }

    /// Non-root nodes below a quarter of their capacity are rebalanced.
    pub(crate) fn is_underfull(&self) -> bool {
        self.used() * MIN_ENTRIES_PER_PAGE < self.capacity()
    }

    pub(crate) fn fits(&self, cell: &Cell) -> bool {
        self.used() + cell.footprint() <= self.capacity()
    }

    // --- entries ----------------------------------------------------------

    fn slot(&self, index: usize) -> usize {
        self.u16_at(HEADER + index * SLOT)
    }

    fn cell_size(&self, at: usize) -> usize {
        CELL_HEADER + self.u16_at(at) + self.u16_at(at + 2)
    }

    pub(crate) fn key(&self, index: usize) -> &[u8] {
        let at = self.slot(index);
        let start = at + CELL_HEADER;
        &self.buf[start..start + self.u16_at(at)]
    }

    pub(crate) fn payload(&self, index: usize) -> &[u8] {
        let at = self.slot(index);
        let start = at + CELL_HEADER + self.u16_at(at);
        &self.buf[start..start + self.u16_at(at + 2)]
    }

    /// Child `index` of an internal node, `0..=len()`.
    pub(crate) fn child(&self, index: usize) -> PageId {
        match index.checked_sub(1) {
            None => self.link_a(),
            Some(entry) => {
                let at = self.slot(entry);
                self.u32_at(at + CELL_HEADER + self.u16_at(at))
            }
        }
    }

    /// Binary search: `Ok` with the matching entry or `Err` with the position
    /// where `key` would be inserted.
    pub(crate) fn search(&self, key: &[u8]) -> std::result::Result<usize, usize> {
        let (mut low, mut high) = (0, self.len());
        while low < high {
            let mid = low + (high - low) / 2;
            match self.key(mid).cmp(key) {
                Ordering::Less => low = mid + 1,
                Ordering::Greater => high = mid,
                Ordering::Equal => return Ok(mid),
            }
        }
        Err(low)
    }

    /// Which child of an internal node covers `key`.
    pub(crate) fn child_index_for(&self, key: &[u8]) -> usize {
        match self.search(key) {
            Ok(entry) => entry + 1,
            Err(position) => position,
        }
    }

    pub(crate) fn cells(&self) -> Vec<Cell> {
        (0..self.len())
            .map(|i| Cell::new(self.key(i), self.payload(i)))
            .collect()
    }

    // --- mutation ---------------------------------------------------------

    fn reset(&mut self, kind: PageKind) {
        self.buf.fill(0);
        self.buf[KIND] = kind as u8;
        self.put_u16(HEAP_START, self.buf.len());
    }

    /// Replaces all entries, keeping the kind and links. This also compacts
    /// the heap.
    pub(crate) fn set_cells(&mut self, cells: &[Cell]) {
        let kind = self.buf[KIND];
        let (a, b) = (self.link_a(), self.link_b());
        self.buf.fill(0);
        self.buf[KIND] = kind;
        self.put_u16(HEAP_START, self.buf.len());
        self.set_link_a(a);
        self.set_link_b(b);
        for (index, cell) in cells.iter().enumerate() {
            self.insert(index, cell);
        }
    }

    /// Inserts `cell` at `index`. The caller has checked [`Page::fits`].
    pub(crate) fn insert(&mut self, index: usize, cell: &Cell) {
        debug_assert!(self.fits(cell));
        let count = self.len();
        let slots_end = HEADER + count * SLOT;
        if self.heap_start() - slots_end < cell.footprint() {
            // Enough space in total, but fragmented by earlier removals.
            let cells = self.cells();
            self.set_cells(&cells);
        }

        let at = self.heap_start() - (cell.footprint() - SLOT);
        let key_at = at + CELL_HEADER;
        let payload_at = key_at + cell.key.len();
        self.put_u16(at, cell.key.len());
        self.put_u16(at + 2, cell.payload.len());
        self.buf[key_at..payload_at].copy_from_slice(&cell.key);
        self.buf[payload_at..payload_at + cell.payload.len()].copy_from_slice(&cell.payload);

        let slot_at = HEADER + index * SLOT;
        self.buf.copy_within(slot_at..slots_end, slot_at + SLOT);
        self.put_u16(slot_at, at);
        self.put_u16(HEAP_START, at);
        self.put_u16(COUNT, count + 1);
    }

    pub(crate) fn remove(&mut self, index: usize) {
        let count = self.len();
        let garbage = self.garbage() + self.cell_size(self.slot(index));
        let slot_at = HEADER + index * SLOT;
        self.buf
            .copy_within(slot_at + SLOT..HEADER + count * SLOT, slot_at);
        self.put_u16(COUNT, count - 1);
        self.put_u16(GARBAGE, garbage);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn leaf_with(keys: &[&str]) -> Page {
        let mut page = Page::new(512, PageKind::Leaf);
        for key in keys {
            let at = page.search(key.as_bytes()).unwrap_err();
            page.insert(at, &Cell::new(key.as_bytes(), b"v"));
        }
        page
    }

    #[test]
    fn keeps_entries_sorted_regardless_of_insert_order() {
        let page = leaf_with(&["m", "a", "z", "f"]);
        let keys: Vec<_> = (0..page.len()).map(|i| page.key(i)).collect();
        assert_eq!(keys, [b"a", b"f", b"m", b"z"]);
        assert_eq!(page.search(b"f"), Ok(1));
        assert_eq!(page.search(b"g"), Err(2));
    }

    #[test]
    fn reuses_space_of_removed_entries() {
        let mut page = Page::new(512, PageKind::Leaf);
        let cell = |i: usize| Cell::new(format!("k{i:02}").as_bytes(), &[7; 50]);
        let mut n = 0;
        while page.fits(&cell(n)) {
            page.insert(n, &cell(n));
            n += 1;
        }
        page.remove(0);
        page.remove(3);
        // Neither hole is contiguous with the free area, so this must compact.
        let last = page.len();
        page.insert(last, &cell(n));
        page.insert(last + 1, &cell(n + 1));
        assert_eq!(page.len(), n);
        assert_eq!(page.key(0), b"k01");
        assert_eq!(page.payload(page.len() - 1), [7; 50]);
        assert_eq!(page.check_layout(), Ok(()));
    }

    #[test]
    fn child_lookup_sends_separator_to_the_right() {
        let mut page = Page::new(512, PageKind::Internal);
        page.set_link_a(10);
        page.insert(0, &Cell::separator(b"g".to_vec(), 11));
        page.insert(1, &Cell::separator(b"p".to_vec(), 12));
        let route = |key: &[u8]| page.child(page.child_index_for(key));
        assert_eq!(route(b"a"), 10);
        assert_eq!(route(b"g"), 11);
        assert_eq!(route(b"o"), 11);
        assert_eq!(route(b"zz"), 12);
    }

    #[test]
    fn detects_bit_flips_and_misplaced_pages() {
        let bytes: Box<[u8]> = leaf_with(&["a", "b"]).seal(7).into();
        assert!(Page::from_disk(7, bytes.clone()).is_ok());
        assert!(Page::from_disk(8, bytes.clone()).is_err());
        let mut flipped = bytes;
        flipped[300] ^= 1;
        assert!(Page::from_disk(7, flipped).is_err());
    }

    #[test]
    fn rejects_bad_offsets_even_with_a_valid_checksum() {
        let mut page = leaf_with(&["a", "b"]);
        page.put_u16(HEADER, 511);
        let bytes: Box<[u8]> = page.seal(7).into();
        assert!(Page::from_disk(7, bytes).is_err());
    }
}
