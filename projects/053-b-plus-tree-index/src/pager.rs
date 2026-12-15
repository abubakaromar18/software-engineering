//! Buffer pool, page allocation and transactions.
//!
//! The pool follows a *no-steal, force* policy: a changed page is never written
//! before commit, and every changed page is written at commit. Uncommitted
//! data therefore never reaches the file, so rolling back is just forgetting
//! the changed pages, and recovery only ever has to redo. The price is that
//! one transaction's changed pages must fit in memory; they are exempt from
//! the pool's capacity limit.

use std::collections::{BTreeMap, HashMap};
use std::sync::Arc;

use crate::error::{Error, Result};
use crate::journal;
use crate::meta::{check_page_size, Meta, META_PAGE};
use crate::page::{Page, PageId, PageKind, NO_PAGE};
use crate::storage::Storage;

/// Counters describing how the buffer pool has behaved since opening.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct PoolStats {
    /// Page requests answered from memory.
    pub hits: u64,
    /// Page requests that had to read the file.
    pub misses: u64,
    /// Clean pages dropped to make room.
    pub evictions: u64,
    /// Pages written to the data file by commits.
    pub pages_written: u64,
}

struct Frame {
    page: Arc<Page>,
    state: FrameState,
}

enum FrameState {
    /// Identical to the file; evictable, keyed in `Pager::lru` by this tick.
    Clean(u64),
    /// Changed since the last commit; pinned until commit or rollback.
    Dirty,
}

#[derive(Clone, Copy, PartialEq)]
enum Health {
    Good,
    NeedsRollback,
    NeedsReopen,
}

pub(crate) struct Pager {
    data: Box<dyn Storage>,
    journal: Box<dyn Storage>,
    page_size: usize,
    pool_pages: usize,
    frames: HashMap<PageId, Frame>,
    /// Clean frames from least to most recently used.
    lru: BTreeMap<u64, PageId>,
    clock: u64,
    /// Metadata including uncommitted changes. Callers may edit it freely
    /// between [`Pager::ensure_usable`] and `commit`.
    pub(crate) meta: Meta,
    committed_meta: Meta,
    health: Health,
    stats: PoolStats,
}

impl Pager {
    /// Recovers an interrupted commit if there is one, then opens the index or
    /// creates an empty one. `page_size` only matters for new indexes.
    pub(crate) fn open(
        mut data: Box<dyn Storage>,
        mut journal: Box<dyn Storage>,
        page_size: usize,
        pool_pages: usize,
    ) -> Result<Self> {
        check_page_size(page_size)?;
        journal::recover(journal.as_mut(), data.as_mut())?;

        let is_new = data.is_empty()?;
        let (meta, page_size) = if is_new {
            let empty = Meta {
                root: NO_PAGE,
                height: 1,
                page_count: 1,
                free_head: NO_PAGE,
                entries: 0,
            };
            (empty, page_size)
        } else {
            Meta::load(data.as_mut())?
        };
        let mut pager = Pager {
            data,
            journal,
            page_size,
            pool_pages: pool_pages.max(1),
            frames: HashMap::new(),
            lru: BTreeMap::new(),
            clock: 0,
            meta,
            committed_meta: meta,
            health: Health::Good,
            stats: PoolStats::default(),
        };
        if is_new {
            pager.meta.root = pager.allocate(PageKind::Leaf)?;
            pager.commit()?;
        }
        Ok(pager)
    }

    pub(crate) fn page_size(&self) -> usize {
        self.page_size
    }

    pub(crate) fn stats(&self) -> PoolStats {
        self.stats
    }

    pub(crate) fn ensure_usable(&self) -> Result<()> {
        match self.health {
            Health::Good => Ok(()),
            Health::NeedsRollback => Err(Error::NeedsRollback),
            Health::NeedsReopen => Err(Error::NeedsReopen),
        }
    }

    /// Called when a multi-page change stopped half-way, leaving the in-memory
    /// tree inconsistent.
    pub(crate) fn require_rollback(&mut self) {
        if self.health == Health::Good {
            self.health = Health::NeedsRollback;
        }
    }

    // --- page access ------------------------------------------------------

    /// Returns a shared handle to a page. The handle stays valid, and keeps
    /// showing the same contents, even if the page is evicted meanwhile.
    pub(crate) fn read(&mut self, id: PageId) -> Result<Arc<Page>> {
        self.ensure_usable()?;
        self.load(id)?;
        Ok(Arc::clone(&self.frames[&id].page))
    }

    /// Returns a page for modification and marks it dirty.
    pub(crate) fn write(&mut self, id: PageId) -> Result<&mut Page> {
        self.ensure_usable()?;
        self.load(id)?;
        let frame = self.frames.get_mut(&id).expect("page was just loaded");
        if let FrameState::Clean(tick) = frame.state {
            self.lru.remove(&tick);
            frame.state = FrameState::Dirty;
        }
        // Clones the bytes only if a reader still holds the old version.
        Ok(Arc::make_mut(&mut frame.page))
    }

    /// Ensures `id` is in the pool and marks it as most recently used.
    fn load(&mut self, id: PageId) -> Result<()> {
        self.clock += 1;
        if let Some(frame) = self.frames.get_mut(&id) {
            self.stats.hits += 1;
            if let FrameState::Clean(tick) = &mut frame.state {
                self.lru.remove(tick);
                *tick = self.clock;
                self.lru.insert(self.clock, id);
            }
            return Ok(());
        }

        if id == META_PAGE || id >= self.meta.page_count {
            return Err(Error::corrupt(id, "link to a page outside the tree"));
        }
        self.stats.misses += 1;
        let mut buf = vec![0; self.page_size].into_boxed_slice();
        self.data
            .read_at(u64::from(id) * self.page_size as u64, &mut buf)?;
        let page = Arc::new(Page::from_disk(id, buf)?);

        self.evict_down_to(self.pool_pages - 1);
        self.lru.insert(self.clock, id);
        let state = FrameState::Clean(self.clock);
        self.frames.insert(id, Frame { page, state });
        Ok(())
    }

    /// Drops least recently used clean pages until at most `target` frames
    /// remain or only dirty ones are left.
    fn evict_down_to(&mut self, target: usize) {
        while self.frames.len() > target {
            let Some((_, id)) = self.lru.pop_first() else {
                return;
            };
            self.frames.remove(&id);
            self.stats.evictions += 1;
        }
    }

    // --- allocation -------------------------------------------------------

    /// Returns an empty, dirty page, reusing a free one if possible.
    pub(crate) fn allocate(&mut self, kind: PageKind) -> Result<PageId> {
        let id = self.meta.free_head;
        if id != NO_PAGE {
            let page_size = self.page_size;
            let page = self.write(id)?;
            if page.kind() != Some(PageKind::Free) {
                return Err(Error::corrupt(id, "page on the free list is in use"));
            }
            let next = page.link_a();
            *page = Page::new(page_size, kind);
            self.meta.free_head = next;
            return Ok(id);
        }

        let id = self.meta.page_count;
        self.meta.page_count = id
            .checked_add(1)
            .ok_or_else(|| Error::corrupt(META_PAGE, "page ids are exhausted"))?;
        let page = Arc::new(Page::new(self.page_size, kind));
        let state = FrameState::Dirty;
        self.frames.insert(id, Frame { page, state });
        Ok(id)
    }

    /// Puts a page on the free list.
    pub(crate) fn free(&mut self, id: PageId) -> Result<()> {
        let mut page = Page::new(self.page_size, PageKind::Free);
        page.set_link_a(self.meta.free_head);
        *self.write(id)? = page;
        self.meta.free_head = id;
        Ok(())
    }

    // --- transactions -----------------------------------------------------

    /// Atomically makes all changes since the last commit durable.
    pub(crate) fn commit(&mut self) -> Result<()> {
        self.ensure_usable()?;
        let mut dirty: Vec<PageId> = self
            .frames
            .iter()
            .filter(|(_, frame)| matches!(frame.state, FrameState::Dirty))
            .map(|(id, _)| *id)
            .collect();
        if dirty.is_empty() && self.meta == self.committed_meta {
            return Ok(());
        }
        // Ascending order turns the data-file writes into a forward sweep.
        dirty.sort_unstable();

        if let Err(e) = self.write_out(&dirty) {
            // The journal may or may not have become durable, so neither the
            // old nor the new state can be assumed. Recovery will tell.
            self.health = Health::NeedsReopen;
            return Err(e);
        }

        self.stats.pages_written += dirty.len() as u64 + 1;
        self.committed_meta = self.meta;
        for id in dirty {
            self.clock += 1;
            self.lru.insert(self.clock, id);
            if let Some(frame) = self.frames.get_mut(&id) {
                frame.state = FrameState::Clean(self.clock);
            }
        }
        self.evict_down_to(self.pool_pages);
        Ok(())
    }

    fn write_out(&mut self, dirty: &[PageId]) -> Result<()> {
        for id in dirty {
            if let Some(frame) = self.frames.get_mut(id) {
                Arc::make_mut(&mut frame.page).seal(*id);
            }
        }
        let mut meta = self.meta.encode(self.page_size);
        let mut images = vec![(META_PAGE, meta.seal(META_PAGE))];
        images.extend(dirty.iter().map(|id| (*id, self.frames[id].page.bytes())));

        journal::write(self.journal.as_mut(), self.page_size, &images)?;
        for (id, image) in &images {
            self.data
                .write_at(u64::from(*id) * self.page_size as u64, image)?;
        }
        self.data.sync()?;
        journal::clear(self.journal.as_mut())
    }

    /// Discards all changes since the last commit.
    pub(crate) fn rollback(&mut self) -> Result<()> {
        if self.health == Health::NeedsReopen {
            return Err(Error::NeedsReopen);
        }
        self.frames
            .retain(|_, frame| matches!(frame.state, FrameState::Clean(_)));
        self.meta = self.committed_meta;
        self.health = Health::Good;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::page::Cell;
    use crate::storage::MemStorage;

    fn pager(pool_pages: usize) -> Pager {
        Pager::open(
            Box::new(MemStorage::default()),
            Box::new(MemStorage::default()),
            512,
            pool_pages,
        )
        .unwrap()
    }

    #[test]
    fn evicts_the_least_recently_used_clean_page() {
        let mut pager = pager(2);
        let a = pager.allocate(PageKind::Leaf).unwrap();
        let b = pager.allocate(PageKind::Leaf).unwrap();
        let c = pager.allocate(PageKind::Leaf).unwrap();
        pager.commit().unwrap();
        for id in [a, b, a, c] {
            pager.read(id).unwrap(); // reading c must evict b, not a
        }
        let before = pager.stats();
        pager.read(a).unwrap();
        assert_eq!(pager.stats().misses, before.misses);
        pager.read(b).unwrap();
        assert_eq!(pager.stats().misses, before.misses + 1);
    }

    #[test]
    fn dirty_pages_are_never_evicted() {
        let mut pager = pager(1);
        let ids: Vec<_> = (0..5)
            .map(|_| pager.allocate(PageKind::Leaf).unwrap())
            .collect();
        for id in &ids {
            pager
                .write(*id)
                .unwrap()
                .insert(0, &Cell::new(&id.to_le_bytes(), b""));
        }
        for id in &ids {
            assert!(pager.frames.contains_key(id), "page {id} was evicted");
        }
        pager.commit().unwrap();
        assert_eq!(pager.frames.len(), 1);
        for id in &ids {
            assert_eq!(pager.read(*id).unwrap().key(0), id.to_le_bytes());
        }
    }

    #[test]
    fn freed_pages_are_reused_before_the_file_grows() {
        let mut pager = pager(8);
        let a = pager.allocate(PageKind::Leaf).unwrap();
        let b = pager.allocate(PageKind::Leaf).unwrap();
        let count = pager.meta.page_count;
        pager.free(a).unwrap();
        pager.free(b).unwrap();
        assert_eq!(pager.allocate(PageKind::Internal).unwrap(), b);
        assert_eq!(pager.allocate(PageKind::Leaf).unwrap(), a);
        assert_eq!(pager.meta.page_count, count);
    }

    #[test]
    fn readers_keep_their_version_of_a_page() {
        let mut pager = pager(8);
        let id = pager.meta.root;
        let before = pager.read(id).unwrap();
        pager
            .write(id)
            .unwrap()
            .insert(0, &Cell::new(b"key", b"value"));
        assert_eq!(before.len(), 0);
        assert_eq!(pager.read(id).unwrap().len(), 1);
    }
}
