//! A compact, versioned, checksummed binary format for indexes.
//!
//! ```text
//! "TSIX" | version: u32 LE | payload | FNV-1a-32 of everything before it: u32 LE
//!
//! payload  := analyzer next_id:var docs postings
//! analyzer := stemming:u8 count:var string*
//! docs     := count:var (id:var name:str body:str length:var)*
//! postings := count:var (term:str n:var (doc_delta:var m:var pos_delta:var*)*)*
//! str      := len:var utf8-bytes
//! ```
//!
//! Integers are LEB128 varints and sorted id/position lists are
//! delta-encoded, so typical postings cost one or two bytes per entry.
//! Terms are written in sorted order, making the output byte-for-byte
//! deterministic for a given index.

use std::collections::HashMap;
use std::fs;
use std::path::Path;

use crate::error::{Error, Result};
use crate::index::{DocId, Document, InvertedIndex, Posting};
use crate::tokenizer::Analyzer;

const MAGIC: &[u8; 4] = b"TSIX";
pub const FORMAT_VERSION: u32 = 1;
const HEADER_LEN: usize = 8;
const CHECKSUM_LEN: usize = 4;

/// Serialises an index to bytes.
pub fn encode(index: &InvertedIndex) -> Vec<u8> {
    let mut w = Writer::default();
    w.buf.extend_from_slice(MAGIC);
    w.buf.extend_from_slice(&FORMAT_VERSION.to_le_bytes());

    let analyzer = index.analyzer();
    w.buf.push(u8::from(analyzer.stemming()));
    let stopwords = analyzer.stopwords_sorted();
    w.varint(stopwords.len() as u64);
    for word in stopwords {
        w.string(word);
    }

    w.varint(u64::from(index.next_id()));
    w.varint(index.len() as u64);
    for doc in index.documents() {
        w.varint(u64::from(doc.id));
        w.string(&doc.name);
        w.string(&doc.body);
        w.varint(u64::from(doc.length));
    }

    let mut terms: Vec<(&str, &[Posting])> = index.terms().collect();
    terms.sort_unstable_by_key(|(term, _)| *term);
    w.varint(terms.len() as u64);
    for (term, list) in terms {
        w.string(term);
        w.varint(list.len() as u64);
        let mut prev_doc = 0;
        for posting in list {
            w.varint(u64::from(posting.doc - prev_doc));
            prev_doc = posting.doc;
            w.varint(posting.positions.len() as u64);
            let mut prev_pos = 0;
            for &pos in &posting.positions {
                w.varint(u64::from(pos - prev_pos));
                prev_pos = pos;
            }
        }
    }

    let checksum = fnv1a(&w.buf);
    w.buf.extend_from_slice(&checksum.to_le_bytes());
    w.buf
}

/// Deserialises and fully validates an index.
pub fn decode(bytes: &[u8]) -> Result<InvertedIndex> {
    if bytes.len() < HEADER_LEN + CHECKSUM_LEN || &bytes[..4] != MAGIC {
        return Err(corrupt("not an index file (bad magic)"));
    }
    let version = u32::from_le_bytes(bytes[4..8].try_into().expect("slice has 4 bytes"));
    if version != FORMAT_VERSION {
        return Err(Error::UnsupportedVersion(version));
    }
    let (body, tail) = bytes.split_at(bytes.len() - CHECKSUM_LEN);
    let stored = u32::from_le_bytes(tail.try_into().expect("slice has 4 bytes"));
    if fnv1a(body) != stored {
        return Err(corrupt("checksum mismatch"));
    }

    let mut r = Reader {
        buf: &body[HEADER_LEN..],
        pos: 0,
    };
    let stemming = match r.byte()? {
        0 => false,
        1 => true,
        other => return Err(corrupt(&format!("invalid stemming flag {other}"))),
    };
    let stopword_count = r.count()?;
    let mut stopwords = Vec::with_capacity(stopword_count);
    for _ in 0..stopword_count {
        stopwords.push(r.string()?);
    }
    let analyzer = Analyzer::new(stopwords, stemming);

    let next_id = r.u32()?;
    let doc_count = r.count()?;
    let mut documents = Vec::with_capacity(doc_count);
    for _ in 0..doc_count {
        let id = r.u32()?;
        let name = r.string()?;
        let body = r.string()?;
        let length = r.u32()?;
        documents.push(Document {
            id,
            name,
            body,
            length,
        });
    }

    let term_count = r.count()?;
    let mut postings = HashMap::with_capacity(term_count);
    for _ in 0..term_count {
        let term = r.string()?;
        let list_len = r.count()?;
        let mut list = Vec::with_capacity(list_len);
        let mut doc: DocId = 0;
        for _ in 0..list_len {
            doc = checked_add(doc, r.u32()?)?;
            let pos_count = r.count()?;
            let mut positions = Vec::with_capacity(pos_count);
            let mut pos = 0u32;
            for _ in 0..pos_count {
                pos = checked_add(pos, r.u32()?)?;
                positions.push(pos);
            }
            list.push(Posting { doc, positions });
        }
        if postings.insert(term, list).is_some() {
            return Err(corrupt("duplicate term"));
        }
    }
    if r.pos != r.buf.len() {
        return Err(corrupt("trailing bytes after payload"));
    }
    InvertedIndex::from_parts(analyzer, documents, postings, next_id)
}

/// Writes the index atomically: to a temporary sibling file, then renamed,
/// so a crash mid-write never leaves a truncated index behind.
pub fn save(index: &InvertedIndex, path: &Path) -> Result<()> {
    let mut tmp = path.as_os_str().to_owned();
    tmp.push(".tmp");
    fs::write(&tmp, encode(index))?;
    fs::rename(&tmp, path)?;
    Ok(())
}

/// Reads and validates an index file.
pub fn load(path: &Path) -> Result<InvertedIndex> {
    decode(&fs::read(path)?)
}

fn corrupt(message: &str) -> Error {
    Error::CorruptIndex(message.to_string())
}

fn checked_add(a: u32, b: u32) -> Result<u32> {
    a.checked_add(b)
        .ok_or_else(|| corrupt("delta overflows u32"))
}

/// 32-bit FNV-1a: tiny, dependency-free, and good enough to catch
/// accidental corruption (it is not a defence against tampering).
fn fnv1a(bytes: &[u8]) -> u32 {
    bytes.iter().fold(0x811c_9dc5u32, |hash, &b| {
        (hash ^ u32::from(b)).wrapping_mul(0x0100_0193)
    })
}

#[derive(Default)]
struct Writer {
    buf: Vec<u8>,
}

impl Writer {
    fn varint(&mut self, mut value: u64) {
        while value >= 0x80 {
            self.buf.push((value as u8) | 0x80);
            value >>= 7;
        }
        self.buf.push(value as u8);
    }

    fn string(&mut self, s: &str) {
        self.varint(s.len() as u64);
        self.buf.extend_from_slice(s.as_bytes());
    }
}

struct Reader<'a> {
    buf: &'a [u8],
    pos: usize,
}

impl Reader<'_> {
    fn byte(&mut self) -> Result<u8> {
        let b = *self
            .buf
            .get(self.pos)
            .ok_or_else(|| corrupt("unexpected end of data"))?;
        self.pos += 1;
        Ok(b)
    }

    fn varint(&mut self) -> Result<u64> {
        let mut value = 0u64;
        for shift in (0..64).step_by(7) {
            let b = self.byte()?;
            value |= u64::from(b & 0x7f) << shift;
            if b & 0x80 == 0 {
                return Ok(value);
            }
        }
        Err(corrupt("varint is too long"))
    }

    fn u32(&mut self) -> Result<u32> {
        u32::try_from(self.varint()?).map_err(|_| corrupt("value does not fit in u32"))
    }

    /// An element count. Each element needs at least one byte, so a count
    /// larger than the remaining input is rejected before we allocate for it.
    fn count(&mut self) -> Result<usize> {
        let n = usize::try_from(self.varint()?).map_err(|_| corrupt("count too large"))?;
        if n > self.buf.len() - self.pos {
            return Err(corrupt("count exceeds remaining data"));
        }
        Ok(n)
    }

    fn string(&mut self) -> Result<String> {
        let len = self.count()?;
        let bytes = &self.buf[self.pos..self.pos + len];
        self.pos += len;
        String::from_utf8(bytes.to_vec()).map_err(|_| corrupt("string is not valid UTF-8"))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample() -> InvertedIndex {
        let mut index = InvertedIndex::default();
        index
            .add_document("one.txt", "Search engines rank documents.")
            .unwrap();
        index
            .add_document(
                "two.txt",
                "Inverted indexes map terms to postings; ünïcode too.",
            )
            .unwrap();
        index.add_document("gone.txt", "temporary").unwrap();
        index.remove_document("gone.txt");
        index
    }

    #[test]
    fn round_trips_and_is_deterministic() {
        let index = sample();
        let bytes = encode(&index);
        let decoded = decode(&bytes).unwrap();
        assert_eq!(decoded, index);
        assert_eq!(encode(&decoded), bytes);
    }

    #[test]
    fn varints_round_trip_edge_values() {
        for value in [0, 1, 127, 128, 300, u64::from(u32::MAX), u64::MAX] {
            let mut w = Writer::default();
            w.varint(value);
            let mut r = Reader {
                buf: &w.buf,
                pos: 0,
            };
            assert_eq!(r.varint().unwrap(), value);
        }
    }

    #[test]
    fn detects_bit_flips_anywhere() {
        let bytes = encode(&sample());
        for i in HEADER_LEN..bytes.len() {
            let mut damaged = bytes.clone();
            damaged[i] ^= 0x01;
            assert!(
                matches!(decode(&damaged), Err(Error::CorruptIndex(_))),
                "flip at byte {i}"
            );
        }
    }

    #[test]
    fn rejects_truncation_bad_magic_and_unknown_versions() {
        let bytes = encode(&sample());
        for len in 0..bytes.len() {
            assert!(decode(&bytes[..len]).is_err(), "truncated to {len}");
        }
        let mut wrong_magic = bytes.clone();
        wrong_magic[0] = b'X';
        assert!(matches!(decode(&wrong_magic), Err(Error::CorruptIndex(_))));
        let mut future = bytes;
        future[4..8].copy_from_slice(&2u32.to_le_bytes());
        assert!(matches!(decode(&future), Err(Error::UnsupportedVersion(2))));
    }
}
