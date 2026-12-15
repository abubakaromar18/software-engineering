//! The crate-wide error type.

use std::{fmt, io};

/// Shorthand for results produced by this crate.
pub type Result<T> = std::result::Result<T, Error>;

/// Everything that can go wrong while using a tree.
#[derive(Debug)]
#[non_exhaustive]
pub enum Error {
    /// The underlying storage failed.
    Io(io::Error),
    /// The file exists but was not created by this crate, or by an
    /// incompatible version of it.
    NotAnIndex(String),
    /// A page failed its checksum or violates a structural invariant.
    Corrupt {
        /// The offending page.
        page: u32,
        /// What was wrong with it.
        reason: String,
    },
    /// The key, or the key and value together, exceed what one page can hold.
    EntryTooLarge {
        /// Size of the rejected key or entry in bytes.
        size: usize,
        /// The largest size that would have been accepted.
        max: usize,
    },
    /// The requested page size is not a power of two in the supported range.
    InvalidPageSize(usize),
    /// Another process has the index open.
    Locked,
    /// An earlier write failed half-way. Call `rollback` to continue from the
    /// last commit.
    NeedsRollback,
    /// An earlier commit failed while writing. Whether it took effect is only
    /// known after reopening the index, which runs recovery.
    NeedsReopen,
}

impl Error {
    pub(crate) fn corrupt(page: u32, reason: impl Into<String>) -> Self {
        Error::Corrupt {
            page,
            reason: reason.into(),
        }
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Io(e) => write!(f, "I/O error: {e}"),
            Error::NotAnIndex(why) => write!(f, "not a usable index file: {why}"),
            Error::Corrupt { page, reason } => write!(f, "page {page} is corrupt: {reason}"),
            Error::EntryTooLarge { size, max } => {
                write!(f, "entry of {size} bytes exceeds the {max}-byte limit")
            }
            Error::InvalidPageSize(size) => write!(
                f,
                "invalid page size {size}: must be a power of two between 512 and 32768"
            ),
            Error::Locked => f.write_str("index is already open in another process"),
            Error::NeedsRollback => {
                f.write_str("an earlier write failed; roll back before continuing")
            }
            Error::NeedsReopen => {
                f.write_str("an earlier commit failed; reopen the index to recover")
            }
        }
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Error::Io(e) => Some(e),
            _ => None,
        }
    }
}

impl From<io::Error> for Error {
    fn from(e: io::Error) -> Self {
        Error::Io(e)
    }
}
