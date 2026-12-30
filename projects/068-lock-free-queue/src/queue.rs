//! The Michael-Scott lock-free queue (PODC 1996).
//!
//! The queue is a singly linked list with a *dummy* node at the front:
//!
//! ```text
//!  head                         tail
//!   │                            │
//!   ▼                            ▼
//! [dummy] ──► [ a ] ──► [ b ] ──► [ c ] ──► null
//! ```
//!
//! * **Enqueue** CASes the last node's `next` from null to the new node (the
//!   linearization point), then *tries* to swing `tail` forward. If that
//!   second CAS loses, someone else already helped.
//! * **Dequeue** CASes `head` from the dummy to its successor (the
//!   linearization point). The successor becomes the new dummy and its value
//!   is moved out; the old dummy is retired to the hazard-pointer domain.
//! * `tail` may lag one node behind the true end. Any thread that observes
//!   this *helps* by advancing it, which is what makes the algorithm lock-free
//!   rather than merely obstruction-free: a stalled enqueuer can never block
//!   others.

use std::fmt;
use std::marker::PhantomData;
use std::mem::MaybeUninit;
use std::ptr;

use crate::hazard::{Domain, Participant, Reclaim};
use crate::sync::{AtomicPtr, CachePadded, Ordering, UnsafeCell};

/// Hazard slot used for `head` (dequeue) or `tail` (enqueue).
const HP_ENDPOINT: usize = 0;
/// Hazard slot used for `head.next` during a dequeue.
const HP_NEXT: usize = 1;

struct Node<T> {
    /// Initialised for every node except the current dummy, whose value has
    /// already been moved out (or never existed, for the initial sentinel).
    value: UnsafeCell<MaybeUninit<T>>,
    next: AtomicPtr<Node<T>>,
    /// Loom cannot observe `free`, so under loom a reclaimed node is leaked
    /// and marked dead with a *tracked write* to this cell, while every
    /// dereference performs a *tracked read*. Loom then reports any access
    /// that races with, or happens after, reclamation — i.e. use-after-free.
    #[cfg(loom)]
    alive: UnsafeCell<bool>,
}

impl<T> Node<T> {
    fn alloc(value: MaybeUninit<T>) -> *mut Self {
        Box::into_raw(Box::new(Self {
            value: UnsafeCell::new(value),
            next: AtomicPtr::new(ptr::null_mut()),
            #[cfg(loom)]
            alive: UnsafeCell::new(true),
        }))
    }

    /// Dereferences a node the caller has protected (or owns).
    ///
    /// # Safety
    /// `ptr` must be non-null and protected by a hazard slot or otherwise
    /// guaranteed not to be reclaimed for the lifetime `'a`.
    unsafe fn get<'a>(ptr: *mut Self) -> &'a Self {
        // SAFETY: guaranteed by the caller.
        let node = unsafe { &*ptr };
        #[cfg(loom)]
        node.alive
            .with(|alive| assert!(unsafe { *alive }, "use after free"));
        node
    }
}

impl<T> Reclaim for Node<T> {
    /// Frees a retired dummy. Its value was moved out, so only the
    /// allocation is released (`MaybeUninit` never drops its contents).
    unsafe fn reclaim(ptr: *mut Self) {
        #[cfg(not(loom))]
        // SAFETY: forwarded from the caller.
        drop(unsafe { Box::from_raw(ptr) });
        #[cfg(loom)]
        // SAFETY: the node is leaked, never freed, so the write is in bounds.
        unsafe {
            (*ptr).alive.with_mut(|alive| *alive = false)
        };
    }
}

/// An unbounded, lock-free, multi-producer multi-consumer FIFO queue.
///
/// Every operation is lock-free: some thread always makes progress, no matter
/// how others are scheduled or suspended. Memory is reclaimed safely with
/// hazard pointers, so `T` needs no `'static` bound and no garbage collector.
///
/// For one-off calls use [`push`](Self::push) and [`pop`](Self::pop). In a
/// hot loop, take a [`Handle`] once with [`handle`](Self::handle) to avoid
/// claiming a hazard record on every call.
///
/// ```
/// use ms_queue::MsQueue;
///
/// let q = MsQueue::new();
/// q.push(1);
/// q.push(2);
/// assert_eq!(q.pop(), Some(1));
/// assert_eq!(q.pop(), Some(2));
/// assert_eq!(q.pop(), None);
/// ```
pub struct MsQueue<T> {
    head: CachePadded<AtomicPtr<Node<T>>>,
    tail: CachePadded<AtomicPtr<Node<T>>>,
    domain: Domain,
    /// The queue logically owns values of type `T` (for drop check).
    _owns: PhantomData<T>,
}

// SAFETY: values are moved between threads through the queue, so `T: Send`
// is required and sufficient. Shared access never yields `&T`, so `T: Sync`
// is not needed.
unsafe impl<T: Send> Send for MsQueue<T> {}
// SAFETY: see above.
unsafe impl<T: Send> Sync for MsQueue<T> {}

impl<T> MsQueue<T> {
    /// Creates an empty queue.
    pub fn new() -> Self {
        let dummy = Node::alloc(MaybeUninit::uninit());
        Self {
            head: CachePadded(AtomicPtr::new(dummy)),
            tail: CachePadded(AtomicPtr::new(dummy)),
            domain: Domain::new(),
            _owns: PhantomData,
        }
    }

    /// Returns a handle that keeps a hazard record claimed until dropped.
    pub fn handle(&self) -> Handle<'_, T> {
        Handle {
            queue: self,
            guard: self.domain.participant(),
        }
    }

    /// Appends `value` to the back of the queue.
    pub fn push(&self, value: T) {
        self.handle().push(value);
    }

    /// Removes the value at the front of the queue, if any.
    pub fn pop(&self) -> Option<T> {
        self.handle().pop()
    }

    /// Returns `true` if the queue was empty at some instant during the call.
    /// Under concurrency the answer may be stale by the time it is used.
    pub fn is_empty(&self) -> bool {
        self.handle().is_empty()
    }

    /// Number of dequeued nodes still awaiting reclamation. Exposed for
    /// diagnostics and tests; bounded by the hazard-pointer scan threshold.
    pub fn retired_len(&mut self) -> usize {
        self.domain.retired_len()
    }

    fn enqueue(&self, guard: &Participant<'_>, value: T) {
        let node = Node::alloc(MaybeUninit::new(value));
        loop {
            let tail = guard.protect(HP_ENDPOINT, &self.tail);
            // SAFETY: `tail` is protected, so it has not been freed.
            let tail_node = unsafe { Node::get(tail) };
            let next = tail_node.next.load(Ordering::Acquire);
            if self.tail.load(Ordering::Acquire) != tail {
                continue; // tail moved under us; re-read a consistent snapshot
            }
            if !next.is_null() {
                // Tail is lagging: help the stalled enqueuer, then retry.
                let _ =
                    self.tail
                        .compare_exchange(tail, next, Ordering::Release, Ordering::Relaxed);
                continue;
            }
            // Linearization point. Release publishes the new node's value.
            let linked = tail_node.next.compare_exchange(
                ptr::null_mut(),
                node,
                Ordering::Release,
                Ordering::Relaxed,
            );
            if linked.is_ok() {
                // Best effort: if this fails, another thread already helped.
                let _ =
                    self.tail
                        .compare_exchange(tail, node, Ordering::Release, Ordering::Relaxed);
                guard.clear(HP_ENDPOINT);
                return;
            }
        }
    }

    fn dequeue(&self, guard: &Participant<'_>) -> Option<T> {
        loop {
            let head = guard.protect(HP_ENDPOINT, &self.head);
            // SAFETY: `head` is protected, so it has not been freed.
            let next = unsafe { Node::get(head) }.next.load(Ordering::Acquire);
            if next.is_null() {
                guard.clear(HP_ENDPOINT);
                return None;
            }
            // `next` is safe to use only if it was still reachable after the
            // announcement. While `head` is still the head, `next` cannot have
            // been dequeued (that requires dequeuing `head` first), and because
            // `head` is itself protected its address cannot be recycled (ABA).
            guard.announce(HP_NEXT, next);
            if self.head.load(Ordering::Acquire) != head {
                continue;
            }
            let tail = self.tail.load(Ordering::Acquire);
            if head == tail {
                // Non-empty but tail still points at the dummy. Advance tail
                // before head may pass it, otherwise tail could dangle.
                let _ =
                    self.tail
                        .compare_exchange(tail, next, Ordering::Release, Ordering::Relaxed);
                continue;
            }
            if self
                .head
                .compare_exchange(head, next, Ordering::AcqRel, Ordering::Relaxed)
                .is_ok()
            {
                // SAFETY: winning the CAS makes us the unique reader of
                // `next.value`, which the enqueuer initialised before its
                // release CAS; `next` is protected by HP_NEXT.
                let value = unsafe { Node::get(next) }
                    .value
                    .with_mut(|slot| unsafe { ptr::read(slot).assume_init() });
                guard.clear(HP_ENDPOINT);
                guard.clear(HP_NEXT);
                // SAFETY: the old dummy is now unreachable from `head`, and
                // tail had already moved past it. Only the CAS winner retires.
                unsafe { guard.retire(&self.domain, head) };
                return Some(value);
            }
        }
    }

    fn is_empty_with(&self, guard: &Participant<'_>) -> bool {
        let head = guard.protect(HP_ENDPOINT, &self.head);
        // SAFETY: `head` is protected, so it has not been freed.
        let empty = unsafe { Node::get(head) }
            .next
            .load(Ordering::Acquire)
            .is_null();
        guard.clear(HP_ENDPOINT);
        empty
    }
}

impl<T> Default for MsQueue<T> {
    fn default() -> Self {
        Self::new()
    }
}

impl<T> Drop for MsQueue<T> {
    fn drop(&mut self) {
        // `&mut self` guarantees no concurrent access, so relaxed loads suffice.
        let dummy = self.head.load(Ordering::Relaxed);
        // SAFETY: every node in the list is owned by the queue. The dummy's
        // value is uninitialised; every later node holds a live value.
        unsafe {
            let mut cur = (*dummy).next.load(Ordering::Relaxed);
            drop(Box::from_raw(dummy));
            while !cur.is_null() {
                let node = Box::from_raw(cur);
                cur = node.next.load(Ordering::Relaxed);
                node.value
                    .with_mut(|slot| ptr::drop_in_place((*slot).as_mut_ptr()));
            }
        }
        // Retired former dummies are freed when `self.domain` drops next.
    }
}

impl<T> fmt::Debug for MsQueue<T> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("MsQueue")
            .field("is_empty", &self.is_empty())
            .finish_non_exhaustive()
    }
}

/// A queue handle that holds a hazard record for its whole lifetime.
///
/// Claiming a record costs a scan of the record list plus a CAS; a handle pays
/// that once. Handles are cheap to create and may be sent between threads,
/// but each one should be used by a single thread at a time (it is `!Sync`):
///
/// ```compile_fail
/// fn assert_sync<T: Sync>(_: &T) {}
/// let q = ms_queue::MsQueue::<u32>::new();
/// assert_sync(&q.handle()); // error: `Cell<()>` cannot be shared between threads
/// ```
pub struct Handle<'q, T> {
    queue: &'q MsQueue<T>,
    guard: Participant<'q>,
}

impl<T> Handle<'_, T> {
    /// Appends `value` to the back of the queue.
    pub fn push(&self, value: T) {
        self.queue.enqueue(&self.guard, value);
    }

    /// Removes the value at the front of the queue, if any.
    pub fn pop(&self) -> Option<T> {
        self.queue.dequeue(&self.guard)
    }

    /// See [`MsQueue::is_empty`].
    pub fn is_empty(&self) -> bool {
        self.queue.is_empty_with(&self.guard)
    }
}

impl<T> fmt::Debug for Handle<'_, T> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Handle").finish_non_exhaustive()
    }
}
