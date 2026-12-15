//! Redo journal: makes writing a set of pages atomic.
//!
//! A commit first writes the new image of every changed page here and syncs.
//! From that moment the commit is durable, and the same images can be copied
//! into the data file in any order: if the process dies half-way through,
//! recovery simply copies them again.
//!
//! ```text
//! magic: 8 | page_size: u32 | count: u32 | crc: u32 | (page_id: u32, image)*
//! ```
//!
//! The checksum covers everything but itself, so a journal that was only
//! partly written is recognised and ignored; the data file has not been
//! touched yet in that case.

use crate::checksum::Crc32;
use crate::error::{Error, Result};
use crate::meta::check_page_size;
use crate::page::PageId;
use crate::storage::Storage;

const MAGIC: &[u8; 8] = b"BPTJRNL1";
const PREFIX: usize = 16;
const HEADER: usize = PREFIX + 4;

fn prefix(page_size: usize, count: u32) -> [u8; PREFIX] {
    let mut bytes = [0; PREFIX];
    bytes[..8].copy_from_slice(MAGIC);
    bytes[8..12].copy_from_slice(&(page_size as u32).to_le_bytes());
    bytes[12..].copy_from_slice(&count.to_le_bytes());
    bytes
}

/// Durably records `pages`, which must all be `page_size` long.
pub(crate) fn write(
    journal: &mut dyn Storage,
    page_size: usize,
    pages: &[(PageId, &[u8])],
) -> Result<()> {
    let prefix = prefix(page_size, pages.len() as u32);
    let mut crc = Crc32::new().update(&prefix);
    let mut offset = HEADER as u64;
    let mut record = Vec::with_capacity(4 + page_size);
    for (id, image) in pages {
        debug_assert_eq!(image.len(), page_size);
        record.clear();
        record.extend_from_slice(&id.to_le_bytes());
        record.extend_from_slice(image);
        crc = crc.update(&record);
        journal.write_at(offset, &record)?;
        offset += record.len() as u64;
    }
    let mut header = prefix.to_vec();
    header.extend_from_slice(&crc.finish().to_le_bytes());
    journal.write_at(0, &header)?;
    journal.sync()?;
    Ok(())
}

/// Empties the journal after its pages have been synced to the data file.
///
/// This needs no sync of its own. If the truncation is lost, recovery replays
/// images the data file already contains; and the next commit's sync replaces
/// this journal before that commit touches the data file.
pub(crate) fn clear(journal: &mut dyn Storage) -> Result<()> {
    journal.set_len(0)?;
    Ok(())
}

/// Finishes a commit that was interrupted after its journal became durable.
/// Returns whether there was one.
pub(crate) fn recover(journal: &mut dyn Storage, data: &mut dyn Storage) -> Result<bool> {
    let Some((page_size, count)) = read_valid_header(journal)? else {
        return Ok(false);
    };
    let mut record = vec![0; 4 + page_size];
    for index in 0..count {
        let (id, image) = read_record(journal, index, &mut record)?;
        data.write_at(u64::from(id) * page_size as u64, image)?;
    }
    data.sync()?;
    clear(journal)?;
    Ok(true)
}

/// Returns the page size and record count if the journal is complete.
fn read_valid_header(journal: &mut dyn Storage) -> Result<Option<(usize, u32)>> {
    let len = journal.len()?;
    if len < HEADER as u64 {
        return Ok(None);
    }
    let mut header = [0; HEADER];
    journal.read_at(0, &mut header)?;
    let field = |at: usize| {
        u32::from_le_bytes([header[at], header[at + 1], header[at + 2], header[at + 3]])
    };
    let (page_size, count, expected) = (field(8) as usize, field(12), field(PREFIX));
    if &header[..8] != MAGIC || check_page_size(page_size).is_err() {
        return Ok(None);
    }
    if len < HEADER as u64 + u64::from(count) * (4 + page_size as u64) {
        return Ok(None);
    }

    let mut crc = Crc32::new().update(&header[..PREFIX]);
    let mut record = vec![0; 4 + page_size];
    for index in 0..count {
        read_record(journal, index, &mut record)?;
        crc = crc.update(&record);
    }
    Ok((crc.finish() == expected).then_some((page_size, count)))
}

fn read_record<'a>(
    journal: &mut dyn Storage,
    index: u32,
    record: &'a mut [u8],
) -> Result<(PageId, &'a [u8])> {
    journal
        .read_at(
            HEADER as u64 + u64::from(index) * record.len() as u64,
            record,
        )
        .map_err(Error::Io)?;
    let (id, image) = record.split_at(4);
    Ok((PageId::from_le_bytes([id[0], id[1], id[2], id[3]]), image))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::storage::MemStorage;

    fn journal_with_two_pages() -> MemStorage {
        let mut journal = MemStorage::default();
        write(&mut journal, 512, &[(0, &[1; 512]), (2, &[3; 512])]).unwrap();
        journal
    }

    #[test]
    fn replays_a_complete_journal_once() {
        let mut journal = journal_with_two_pages();
        let mut data = MemStorage::new(vec![9; 1024]);
        assert!(recover(&mut journal, &mut data).unwrap());

        let mut bytes = vec![0; 1536];
        data.read_at(0, &mut bytes).unwrap();
        assert_eq!(bytes[..512], [1; 512]);
        assert_eq!(bytes[512..1024], [9; 512]);
        assert_eq!(bytes[1024..], [3; 512]);

        assert!(!recover(&mut journal, &mut data).unwrap());
    }

    #[test]
    fn ignores_truncated_or_damaged_journals() {
        let full = journal_with_two_pages().len().unwrap();
        for len in [0, 10, HEADER as u64, full - 1] {
            let mut journal = journal_with_two_pages();
            journal.set_len(len).unwrap();
            let mut data = MemStorage::default();
            assert!(!recover(&mut journal, &mut data).unwrap(), "length {len}");
            assert!(data.is_empty().unwrap());
        }
        let mut journal = journal_with_two_pages();
        journal.write_at(600, &[0xFF]).unwrap();
        assert!(!recover(&mut journal, &mut MemStorage::default()).unwrap());
    }
}
