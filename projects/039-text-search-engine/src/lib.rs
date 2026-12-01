//! A small but complete full-text search engine.
//!
//! ```
//! use text_search_engine::{Bm25, InvertedIndex, Query, Searcher};
//!
//! let mut index = InvertedIndex::default();
//! index.add_document("a", "Inverted indexes power search engines").unwrap();
//! index.add_document("b", "Search trees keep keys in order").unwrap();
//!
//! let query = Query::parse("+search \"inverted index\"", index.analyzer()).unwrap();
//! let hits = Searcher::new(&index, &Bm25::default()).search(&query, 10);
//! assert_eq!(hits[0].name, "a");
//! ```
#![forbid(unsafe_code)]
#![warn(missing_debug_implementations)]

pub mod cli;
pub mod error;
pub mod index;
pub mod persist;
pub mod query;
pub mod scoring;
pub mod search;
mod set_ops;
pub mod snippet;
pub mod tokenizer;

pub use error::{Error, Result};
pub use index::{DocId, Document, InvertedIndex, Posting};
pub use query::{Clause, Matcher, Occur, Query};
pub use scoring::{Bm25, CorpusStats, Scorer, TfIdf};
pub use search::{Hit, Searcher};
pub use tokenizer::{Analyzer, Token};
