//! The crate-wide error type.

use std::fmt;
use std::io;

/// Everything that can go wrong while building, querying or persisting an index.
#[derive(Debug)]
pub enum Error {
    /// An underlying filesystem or stream operation failed.
    Io(io::Error),
    /// The query string could not be parsed. `position` is a byte offset.
    QueryParse { position: usize, message: String },
    /// A document with this name is already in the index.
    DuplicateDocument(String),
    /// A scoring parameter was outside its valid range.
    InvalidParameter(String),
    /// A persisted index failed validation (bad magic, checksum, structure...).
    CorruptIndex(String),
    /// A persisted index was written by an incompatible format version.
    UnsupportedVersion(u32),
    /// The 32-bit document id space has been used up.
    IndexFull,
}

/// Convenience alias used throughout the crate.
pub type Result<T> = std::result::Result<T, Error>;

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Io(err) => write!(f, "I/O error: {err}"),
            Error::QueryParse { position, message } => {
                write!(f, "invalid query at byte {position}: {message}")
            }
            Error::DuplicateDocument(name) => write!(f, "document '{name}' is already indexed"),
            Error::InvalidParameter(message) => write!(f, "invalid parameter: {message}"),
            Error::CorruptIndex(message) => write!(f, "corrupt index: {message}"),
            Error::UnsupportedVersion(version) => {
                write!(f, "unsupported index format version {version}")
            }
            Error::IndexFull => write!(f, "the index cannot hold any more documents"),
        }
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Error::Io(err) => Some(err),
            _ => None,
        }
    }
}

impl From<io::Error> for Error {
    fn from(err: io::Error) -> Self {
        Error::Io(err)
    }
}
