//! CRC-32 (IEEE 802.3), usable incrementally.
//!
//! Every page is checksummed whenever it is read or written, so this uses
//! "slicing by 8": eight tables let it consume eight bytes per step instead of
//! one, which is several times faster than the textbook loop.

/// `TABLES[n][b]` is the effect of byte `b` followed by `n` zero bytes.
static TABLES: [[u32; 256]; 8] = build_tables();

const fn build_tables() -> [[u32; 256]; 8] {
    let mut tables = [[0u32; 256]; 8];
    let mut i = 0;
    while i < 256 {
        let mut crc = i as u32;
        let mut bit = 0;
        while bit < 8 {
            crc = if crc & 1 == 1 {
                (crc >> 1) ^ 0xEDB8_8320
            } else {
                crc >> 1
            };
            bit += 1;
        }
        tables[0][i] = crc;
        i += 1;
    }
    let mut n = 1;
    while n < 8 {
        let mut i = 0;
        while i < 256 {
            let shorter = tables[n - 1][i];
            tables[n][i] = (shorter >> 8) ^ tables[0][(shorter & 0xFF) as usize];
            i += 1;
        }
        n += 1;
    }
    tables
}

/// Incremental CRC-32 state.
#[derive(Clone, Copy)]
pub(crate) struct Crc32(u32);

impl Crc32 {
    pub(crate) fn new() -> Self {
        Crc32(!0)
    }

    pub(crate) fn update(mut self, bytes: &[u8]) -> Self {
        let mut chunks = bytes.chunks_exact(8);
        for chunk in &mut chunks {
            let state = self.0.to_le_bytes();
            let mut crc = 0;
            for (i, &byte) in chunk.iter().enumerate() {
                let byte = if i < 4 { byte ^ state[i] } else { byte };
                crc ^= TABLES[7 - i][usize::from(byte)];
            }
            self.0 = crc;
        }
        for &byte in chunks.remainder() {
            let index = (self.0 ^ u32::from(byte)) & 0xFF;
            self.0 = (self.0 >> 8) ^ TABLES[0][index as usize];
        }
        self
    }

    pub(crate) fn finish(self) -> u32 {
        !self.0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn matches_the_published_check_value() {
        assert_eq!(Crc32::new().update(b"123456789").finish(), 0xCBF4_3926);
    }

    #[test]
    fn incremental_equals_one_shot() {
        let split = Crc32::new().update(b"1234").update(b"56789").finish();
        assert_eq!(split, Crc32::new().update(b"123456789").finish());
    }

    #[test]
    fn every_split_position_agrees() {
        let bytes: Vec<u8> = (0..40u32).map(|i| (i * 37 % 251) as u8).collect();
        let bytewise = bytes
            .iter()
            .fold(Crc32::new(), |crc, byte| crc.update(&[*byte]))
            .finish();
        for at in 0..=bytes.len() {
            let crc = Crc32::new().update(&bytes[..at]).update(&bytes[at..]);
            assert_eq!(crc.finish(), bytewise, "split at {at}");
        }
    }
}
