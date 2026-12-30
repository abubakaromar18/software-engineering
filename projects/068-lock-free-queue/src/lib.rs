//! # ms-queue
//!
//! A Michael-Scott lock-free MPMC queue with hazard-pointer memory
//! reclamation, written against a swappable synchronization layer so the
//! same code is exhaustively model-checked with [loom](https://docs.rs/loom).
//!
//! * [`MsQueue`] — the queue itself.
//! * [`Handle`] — a reusable per-thread handle for hot loops.
//!
//! See the crate README for the algorithm, memory-ordering argument and
//! benchmark results.

#![warn(missing_docs, missing_debug_implementations)]

mod hazard;
mod queue;
mod sync;

pub use queue::{Handle, MsQueue};
