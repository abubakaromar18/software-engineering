//! A simulated disk that loses, reorders and tears unsynced writes.

use std::io;
use std::sync::{Arc, Mutex, MutexGuard};

use bptree::{BTree, Options, Result, Storage};

/// Small, reproducible pseudo-random generator (SplitMix64).
pub struct Rng(pub u64);

impl Rng {
    pub fn next(&mut self) -> u64 {
        self.0 = self.0.wrapping_add(0x9E37_79B9_7F4A_7C15);
        let mut z = self.0;
        z = (z ^ (z >> 30)).wrapping_mul(0xBF58_476D_1CE4_E5B9);
        z = (z ^ (z >> 27)).wrapping_mul(0x94D0_49BB_1331_11EB);
        z ^ (z >> 31)
    }

    pub fn below(&mut self, bound: u64) -> u64 {
        self.next() % bound
    }
}

enum Pending {
    Write(usize, Vec<u8>),
    SetLen(usize),
}

impl Pending {
    fn apply(&self, bytes: &mut Vec<u8>) {
        match self {
            Pending::Write(offset, data) => {
                let end = offset + data.len();
                if bytes.len() < end {
                    bytes.resize(end, 0);
                }
                bytes[*offset..end].copy_from_slice(data);
            }
            Pending::SetLen(len) => bytes.resize(*len, 0),
        }
    }
}

#[derive(Default)]
struct SimFile {
    /// What reads return: every write so far.
    visible: Vec<u8>,
    /// What is guaranteed to survive a crash.
    durable: Vec<u8>,
    pending: Vec<Pending>,
}

struct State {
    files: [SimFile; 2],
    operations: usize,
    crash_at: Option<usize>,
}

/// Two files, data and journal, on one disk.
#[derive(Clone)]
pub struct SimDisk(Arc<Mutex<State>>);

impl SimDisk {
    pub fn new() -> Self {
        SimDisk(Arc::new(Mutex::new(State {
            files: Default::default(),
            operations: 0,
            crash_at: None,
        })))
    }

    fn state(&self) -> MutexGuard<'_, State> {
        self.0.lock().unwrap()
    }

    /// Makes the modifying operation after `operations` more ones fail, along
    /// with everything that follows.
    pub fn crash_after(&self, operations: usize) {
        let mut state = self.state();
        state.crash_at = Some(state.operations + operations);
    }

    /// Modifying operations performed so far.
    pub fn operations(&self) -> usize {
        self.state().operations
    }

    /// Restarts the machine. Each unsynced operation independently survives,
    /// vanishes, or, for writes, survives only in part.
    pub fn restart(&self, rng: &mut Rng) {
        let mut state = self.state();
        state.crash_at = None;
        for file in &mut state.files {
            for mut operation in std::mem::take(&mut file.pending) {
                match rng.below(3) {
                    0 => continue,
                    1 => {
                        if let Pending::Write(_, data) = &mut operation {
                            data.truncate(rng.below(data.len() as u64 + 1) as usize);
                        }
                    }
                    _ => {}
                }
                operation.apply(&mut file.durable);
            }
            file.visible = file.durable.clone();
        }
    }

    pub fn open(&self, options: Options) -> Result<BTree> {
        let file = |index| {
            Box::new(Handle {
                disk: self.clone(),
                index,
            })
        };
        BTree::open_with(file(0), file(1), options)
    }
}

struct Handle {
    disk: SimDisk,
    index: usize,
}

impl Handle {
    fn modify(&self, change: impl FnOnce(&mut SimFile)) -> io::Result<()> {
        let mut state = self.disk.state();
        if state.crash_at.is_some_and(|at| state.operations >= at) {
            return Err(io::Error::other("simulated crash"));
        }
        state.operations += 1;
        change(&mut state.files[self.index]);
        Ok(())
    }

    fn buffer(&self, operation: Pending) -> io::Result<()> {
        self.modify(|file| {
            operation.apply(&mut file.visible);
            file.pending.push(operation);
        })
    }
}

impl Storage for Handle {
    fn read_at(&mut self, offset: u64, buf: &mut [u8]) -> io::Result<()> {
        let state = self.disk.state();
        let start = offset as usize;
        let source = state.files[self.index]
            .visible
            .get(start..start + buf.len())
            .ok_or(io::ErrorKind::UnexpectedEof)?;
        buf.copy_from_slice(source);
        Ok(())
    }

    fn write_at(&mut self, offset: u64, data: &[u8]) -> io::Result<()> {
        self.buffer(Pending::Write(offset as usize, data.to_vec()))
    }

    fn len(&mut self) -> io::Result<u64> {
        Ok(self.disk.state().files[self.index].visible.len() as u64)
    }

    fn set_len(&mut self, len: u64) -> io::Result<()> {
        self.buffer(Pending::SetLen(len as usize))
    }

    fn sync(&mut self) -> io::Result<()> {
        self.modify(|file| {
            file.pending.clear();
            file.durable = file.visible.clone();
        })
    }
}
