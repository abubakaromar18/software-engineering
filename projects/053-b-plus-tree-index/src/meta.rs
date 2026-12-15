//! Page 0: everything needed to find the rest of the tree.

use crate::error::{Error, Result};
use crate::page::{Page, PageId, PageKind, MAX_PAGE_SIZE, MIN_PAGE_SIZE};
use crate::storage::Storage;

const MAGIC: &[u8; 8] = b"BPTINDEX";
const VERSION: u32 = 1;

const MAGIC_AT: usize = 8;
const VERSION_AT: usize = 16;
const PAGE_SIZE_AT: usize = 20;
const ROOT_AT: usize = 24;
const HEIGHT_AT: usize = 28;
const PAGE_COUNT_AT: usize = 32;
const FREE_HEAD_AT: usize = 36;
const ENTRIES_LOW_AT: usize = 40;
const ENTRIES_HIGH_AT: usize = 44;

pub(crate) const META_PAGE: PageId = 0;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Meta {
    pub(crate) root: PageId,
    /// Number of levels; a tree whose root is a leaf has height 1.
    pub(crate) height: u32,
    /// Pages in the file, including this one and free pages.
    pub(crate) page_count: u32,
    /// Head of the linked list of free pages.
    pub(crate) free_head: PageId,
    pub(crate) entries: u64,
}

pub(crate) fn check_page_size(size: usize) -> Result<()> {
    if size.is_power_of_two() && (MIN_PAGE_SIZE..=MAX_PAGE_SIZE).contains(&size) {
        Ok(())
    } else {
        Err(Error::InvalidPageSize(size))
    }
}

impl Meta {
    pub(crate) fn encode(&self, page_size: usize) -> Page {
        let mut page = Page::new(page_size, PageKind::Meta);
        page.bytes_mut()[MAGIC_AT..MAGIC_AT + MAGIC.len()].copy_from_slice(MAGIC);
        page.put_u32(VERSION_AT, VERSION);
        page.put_u32(PAGE_SIZE_AT, page_size as u32);
        page.put_u32(ROOT_AT, self.root);
        page.put_u32(HEIGHT_AT, self.height);
        page.put_u32(PAGE_COUNT_AT, self.page_count);
        page.put_u32(FREE_HEAD_AT, self.free_head);
        page.put_u32(ENTRIES_LOW_AT, self.entries as u32);
        page.put_u32(ENTRIES_HIGH_AT, (self.entries >> 32) as u32);
        page
    }

    /// Reads the metadata and the page size it was written with.
    pub(crate) fn load(data: &mut dyn Storage) -> Result<(Self, usize)> {
        // The page size is not known yet, but this prefix always exists.
        let mut prefix = [0; MIN_PAGE_SIZE];
        if data.len()? < prefix.len() as u64 {
            return Err(Error::NotAnIndex("file is too short".into()));
        }
        data.read_at(0, &mut prefix)?;
        if &prefix[MAGIC_AT..MAGIC_AT + MAGIC.len()] != MAGIC {
            return Err(Error::NotAnIndex("magic bytes are missing".into()));
        }
        let field = |at: usize| {
            u32::from_le_bytes([prefix[at], prefix[at + 1], prefix[at + 2], prefix[at + 3]])
        };
        let version = field(VERSION_AT);
        if version != VERSION {
            return Err(Error::NotAnIndex(format!(
                "format version {version} is not supported"
            )));
        }
        let page_size = field(PAGE_SIZE_AT) as usize;
        check_page_size(page_size)?;

        let mut buf = vec![0; page_size].into_boxed_slice();
        data.read_at(0, &mut buf)?;
        let page = Page::from_disk(META_PAGE, buf)?;
        let meta = Meta {
            root: page.u32_at(ROOT_AT),
            height: page.u32_at(HEIGHT_AT),
            page_count: page.u32_at(PAGE_COUNT_AT),
            free_head: page.u32_at(FREE_HEAD_AT),
            entries: u64::from(page.u32_at(ENTRIES_LOW_AT))
                | u64::from(page.u32_at(ENTRIES_HIGH_AT)) << 32,
        };
        if meta.height == 0 {
            return Err(Error::corrupt(META_PAGE, "tree height is zero"));
        }
        Ok((meta, page_size))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::storage::MemStorage;

    #[test]
    fn round_trips() {
        let meta = Meta {
            root: 3,
            height: 2,
            page_count: 9,
            free_head: 5,
            entries: 0x1_0000_0002,
        };
        let bytes = meta.encode(1024).seal(META_PAGE).to_vec();
        let loaded = Meta::load(&mut MemStorage::new(bytes)).unwrap();
        assert_eq!(loaded, (meta, 1024));
    }

    #[test]
    fn page_size_must_be_a_supported_power_of_two() {
        assert!(check_page_size(4096).is_ok());
        for bad in [0, 256, 4095, 65536] {
            assert!(check_page_size(bad).is_err(), "{bad}");
        }
    }
}
