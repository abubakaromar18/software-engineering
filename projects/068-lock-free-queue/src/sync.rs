//! Synchronization primitives, swappable for loom's model-checked versions.
//!
//! Every atomic and every interior-mutable cell in the crate goes through this
//! module. A normal build uses `std`; building with `RUSTFLAGS="--cfg loom"`
//! substitutes loom's instrumented types so the model checker can explore all
//! legal interleavings and memory-ordering outcomes of the algorithms.

#[cfg(loom)]
pub(crate) use loom::cell::UnsafeCell;
#[cfg(loom)]
pub(crate) use loom::sync::atomic::{fence, AtomicBool, AtomicPtr, Ordering};

#[cfg(not(loom))]
pub(crate) use std::sync::atomic::{fence, AtomicBool, AtomicPtr, Ordering};

/// A `std::cell::UnsafeCell` with loom's closure-based access API.
///
/// Loom tracks every access to its `UnsafeCell` to detect data races; to keep
/// one code path for both builds, the std version exposes the same shape.
#[cfg(not(loom))]
#[derive(Debug)]
pub(crate) struct UnsafeCell<T>(std::cell::UnsafeCell<T>);

#[cfg(not(loom))]
impl<T> UnsafeCell<T> {
    pub(crate) const fn new(value: T) -> Self {
        Self(std::cell::UnsafeCell::new(value))
    }

    /// Runs `f` with a mutable raw pointer to the contents. The caller is
    /// responsible for guaranteeing exclusive access for the duration.
    pub(crate) fn with_mut<R>(&self, f: impl FnOnce(*mut T) -> R) -> R {
        f(self.0.get())
    }
}

/// Aligns (and therefore pads) a value to its own cache line(s).
///
/// The queue's `head` is hammered by consumers and its `tail` by producers.
/// Without padding they would share a line and every CAS on one would
/// invalidate the other in all cores' caches ("false sharing"). 128 bytes
/// covers adjacent-line prefetching on x86 and the 128-byte lines on Apple
/// silicon.
#[repr(align(128))]
#[derive(Debug)]
pub(crate) struct CachePadded<T>(pub(crate) T);

impl<T> std::ops::Deref for CachePadded<T> {
    type Target = T;

    fn deref(&self) -> &T {
        &self.0
    }
}
