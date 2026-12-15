//! Full structural check of an index, used by tests and `bpt check`.

use std::collections::HashSet;

use crate::error::{Error, Result};
use crate::meta::META_PAGE;
use crate::page::{PageId, PageKind, NO_PAGE};
use crate::pager::Pager;
use crate::tree::read_node;

/// The shape of a tree, as measured by [`BTree::verify`](crate::BTree::verify).
#[derive(Debug, Clone, Default, PartialEq)]
pub struct TreeStats {
    /// Bytes per page.
    pub page_size: usize,
    /// Levels from the root to the leaves, counting both.
    pub height: u32,
    /// Number of entries.
    pub entries: u64,
    /// Pages holding entries.
    pub leaf_pages: u64,
    /// Pages holding separators and child links.
    pub internal_pages: u64,
    /// Pages waiting to be reused.
    pub free_pages: u64,
    /// Average used fraction of the leaf pages, `0.0..=1.0`.
    pub leaf_fill: f64,
}

pub(crate) fn verify(pager: &mut Pager) -> Result<TreeStats> {
    let meta = pager.meta;
    let mut walk = Walk {
        stats: TreeStats {
            page_size: pager.page_size(),
            height: meta.height,
            ..TreeStats::default()
        },
        pager,
        seen: HashSet::from([META_PAGE]),
        previous_leaf: NO_PAGE,
        expected_leaf: None,
        used_leaf_bytes: 0,
    };
    walk.node(meta.root, meta.height, KeyRange::default(), true)?;
    if walk.expected_leaf != Some(NO_PAGE) {
        return Err(Error::corrupt(
            walk.previous_leaf,
            "last leaf has a successor",
        ));
    }
    walk.free_list(meta.free_head)?;

    if walk.stats.entries != meta.entries {
        return Err(Error::corrupt(META_PAGE, "entry count is wrong"));
    }
    if walk.seen.len() as u64 != u64::from(meta.page_count) {
        return Err(Error::corrupt(META_PAGE, "some pages are unreachable"));
    }
    let leaf_bytes = walk.stats.leaf_pages * crate::page::capacity(walk.stats.page_size) as u64;
    walk.stats.leaf_fill = walk.used_leaf_bytes as f64 / leaf_bytes as f64;
    Ok(walk.stats)
}

/// Keys allowed in a subtree: `low <= key < high`.
#[derive(Clone, Copy, Default)]
struct KeyRange<'a> {
    low: Option<&'a [u8]>,
    high: Option<&'a [u8]>,
}

impl KeyRange<'_> {
    fn contains(&self, key: &[u8]) -> bool {
        self.low.is_none_or(|low| low <= key) && self.high.is_none_or(|high| key < high)
    }
}

struct Walk<'a> {
    pager: &'a mut Pager,
    stats: TreeStats,
    seen: HashSet<PageId>,
    previous_leaf: PageId,
    /// Where the previous leaf's `next` link points; `None` before the first.
    expected_leaf: Option<PageId>,
    used_leaf_bytes: u64,
}

impl Walk<'_> {
    fn visit(&mut self, id: PageId) -> Result<()> {
        if self.seen.insert(id) {
            Ok(())
        } else {
            Err(Error::corrupt(id, "page is referenced twice"))
        }
    }

    fn node(
        &mut self,
        id: PageId,
        level: u32,
        range: KeyRange<'_>,
        on_right_edge: bool,
    ) -> Result<()> {
        self.visit(id)?;
        let is_leaf = level == 1;
        let kind = if is_leaf {
            PageKind::Leaf
        } else {
            PageKind::Internal
        };
        let page = read_node(self.pager, id, kind)?;

        for index in 0..page.len() {
            let key = page.key(index);
            if !range.contains(key) {
                return Err(Error::corrupt(id, "key is outside its parent's range"));
            }
            if index > 0 && page.key(index - 1) >= key {
                return Err(Error::corrupt(id, "keys are not in ascending order"));
            }
        }
        // The right edge may be sparse because of appending splits.
        if !on_right_edge && page.is_underfull() {
            return Err(Error::corrupt(id, "node is less than a quarter full"));
        }
        if page.len() == 0 && !(is_leaf && level == self.stats.height) {
            return Err(Error::corrupt(id, "node is empty"));
        }

        if is_leaf {
            if page.link_b() != self.previous_leaf
                || self.expected_leaf.is_some_and(|expected| expected != id)
            {
                return Err(Error::corrupt(id, "leaf links are inconsistent"));
            }
            self.previous_leaf = id;
            self.expected_leaf = Some(page.link_a());
            self.stats.leaf_pages += 1;
            self.stats.entries += page.len() as u64;
            self.used_leaf_bytes += page.used() as u64;
            return Ok(());
        }

        self.stats.internal_pages += 1;
        for index in 0..=page.len() {
            let child_range = KeyRange {
                low: index
                    .checked_sub(1)
                    .map_or(range.low, |i| Some(page.key(i))),
                high: if index < page.len() {
                    Some(page.key(index))
                } else {
                    range.high
                },
            };
            self.node(
                page.child(index),
                level - 1,
                child_range,
                on_right_edge && index == page.len(),
            )?;
        }
        Ok(())
    }

    fn free_list(&mut self, mut id: PageId) -> Result<()> {
        while id != NO_PAGE {
            self.visit(id)?;
            id = read_node(self.pager, id, PageKind::Free)?.link_a();
            self.stats.free_pages += 1;
        }
        Ok(())
    }
}
