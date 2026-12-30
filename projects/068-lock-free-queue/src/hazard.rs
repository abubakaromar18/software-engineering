//! Hazard-pointer memory reclamation.
//!
//! In a lock-free structure a thread may hold a raw pointer to a node that
//! another thread has just unlinked. Freeing that node immediately would be a
//! use-after-free; never freeing it is a leak. Hazard pointers (Michael, 2004)
//! solve this: before dereferencing a shared pointer, a thread *announces* it
//! in a hazard slot that every reclaimer must consult. Unlinked nodes are
//! *retired* into a private list and freed only once no slot names them.
//!
//! # Design
//!
//! * A [`Domain`] owns an append-only, lock-free list of [`Record`]s. Records
//!   are never freed while the domain lives, so traversing the list is always
//!   safe without further protection.
//! * A thread borrows a record by flipping its `active` flag with a CAS and
//!   gets a [`Participant`] guard. The record carries both the hazard slots
//!   and the retired list, so the retired list is only ever touched by the
//!   record's current owner — no thread-locals and no shared retire queue.
//! * When the retired list reaches a threshold, the owner *scans*: it
//!   snapshots every hazard slot in the domain and frees each retired pointer
//!   that is not in the snapshot. Amortised cost per retire is O(1) and the
//!   number of unreclaimed nodes is bounded by
//!   `records × (THRESHOLD + slots in the domain)`.
//!
//! # Memory ordering
//!
//! Protection is a store→load ("Dekker") pattern: the reader stores the hazard
//! and then re-reads the source pointer; the reclaimer unlinks the node and
//! then reads the hazards. Acquire/release cannot order a store before a later
//! load, so both sides issue `fence(SeqCst)`. Either the reclaimer sees the
//! hazard (and keeps the node) or the reader sees the unlink (and retries).
//!
//! Every hazard store is `Release` and every scan load is `Acquire`, so a
//! reclaimer that reads *any* later value of a slot — null or a different
//! pointer — is ordered after the reader's use of what the slot held before.

use std::cell::Cell;
use std::marker::PhantomData;
use std::ptr;

use crate::sync::{fence, AtomicBool, AtomicPtr, Ordering, UnsafeCell};

/// Hazard slots per participant. The Michael-Scott queue needs two: one for
/// `head`/`tail` and one for `head.next` during a dequeue.
pub(crate) const SLOTS: usize = 2;

/// Retired nodes a participant accumulates before attempting reclamation.
/// Loom uses 1 so that scans happen inside the small models it can explore.
#[cfg(not(loom))]
const RECLAIM_THRESHOLD: usize = 64;
#[cfg(loom)]
const RECLAIM_THRESHOLD: usize = 1;

/// A type-erased pointer awaiting reclamation.
struct Retired {
    ptr: *mut u8,
    deleter: unsafe fn(*mut u8),
}

impl Retired {
    /// # Safety
    /// Must be called at most once, when no thread can access `ptr`.
    unsafe fn reclaim(self) {
        // SAFETY: forwarded from the caller; `deleter` matches `ptr`'s type.
        unsafe { (self.deleter)(self.ptr) }
    }
}

/// How a retired object is destroyed once no hazard slot names it.
///
/// Usually this just frees the `Box`. Keeping it a trait lets the queue swap
/// in an instrumented "free" under loom, which cannot observe real
/// deallocation (see `queue::Node`).
pub(crate) trait Reclaim {
    /// # Safety
    /// `ptr` must come from `Box::<Self>::into_raw`, be unreachable and
    /// unprotected, and be reclaimed exactly once.
    unsafe fn reclaim(ptr: *mut Self);
}

/// Restores the type of an erased pointer and reclaims it.
///
/// # Safety
/// `ptr` must have been erased from a `*mut T`; see [`Reclaim::reclaim`].
unsafe fn reclaim_erased<T: Reclaim>(ptr: *mut u8) {
    // SAFETY: guaranteed by the caller.
    unsafe { T::reclaim(ptr.cast::<T>()) }
}

/// Per-participant state, published once and never freed before the domain.
pub(crate) struct Record {
    hazards: [AtomicPtr<u8>; SLOTS],
    active: AtomicBool,
    /// Written once before the record is published, immutable afterwards.
    next: *mut Record,
    /// Only accessed by the participant that currently owns this record.
    retired: UnsafeCell<Vec<Retired>>,
}

impl Record {
    fn new_owned() -> Self {
        Self {
            hazards: std::array::from_fn(|_| AtomicPtr::new(ptr::null_mut())),
            active: AtomicBool::new(true),
            next: ptr::null_mut(),
            retired: UnsafeCell::new(Vec::new()),
        }
    }
}

// SAFETY: the hazards and flag are atomics; `next` is immutable after
// publication; `retired` is accessed only by the record's exclusive owner,
// with ownership transferred through the acquire/release `active` flag.
unsafe impl Send for Record {}
// SAFETY: see above.
unsafe impl Sync for Record {}

/// A set of participants that protect and reclaim the same family of nodes.
pub(crate) struct Domain {
    records: AtomicPtr<Record>,
}

// SAFETY: the domain only hands out records through the `active` protocol and
// only reclaims retired nodes under the hazard-pointer rules. Callers that
// retire nodes containing `T` must themselves require `T: Send`.
unsafe impl Send for Domain {}
// SAFETY: see above.
unsafe impl Sync for Domain {}

impl Domain {
    pub(crate) fn new() -> Self {
        Self {
            records: AtomicPtr::new(ptr::null_mut()),
        }
    }

    /// Claims an idle record, or publishes a new one if all are busy.
    pub(crate) fn participant(&self) -> Participant<'_> {
        let mut cur = self.records.load(Ordering::Acquire);
        while !cur.is_null() {
            // SAFETY: records are never freed while `self` is alive.
            let rec = unsafe { &*cur };
            // Cheap relaxed check first to avoid a CAS on obviously busy records.
            if !rec.active.load(Ordering::Relaxed)
                && rec
                    .active
                    .compare_exchange(false, true, Ordering::Acquire, Ordering::Relaxed)
                    .is_ok()
            {
                return Participant::new(rec);
            }
            cur = rec.next;
        }

        let rec = Box::into_raw(Box::new(Record::new_owned()));
        let mut head = self.records.load(Ordering::Relaxed);
        loop {
            // SAFETY: `rec` is not yet shared, so this plain write is exclusive.
            unsafe { (*rec).next = head };
            match self.records.compare_exchange_weak(
                head,
                rec,
                Ordering::Release,
                Ordering::Relaxed,
            ) {
                Ok(_) => break,
                Err(actual) => head = actual,
            }
        }
        // SAFETY: published records live as long as the domain.
        Participant::new(unsafe { &*rec })
    }

    /// Iterates over all published records.
    fn records(&self) -> impl Iterator<Item = &Record> {
        let mut cur = self.records.load(Ordering::Acquire);
        std::iter::from_fn(move || {
            // SAFETY: records are never freed while `self` is alive.
            let rec = unsafe { cur.as_ref()? };
            cur = rec.next;
            Some(rec)
        })
    }

    /// Total number of retired-but-unreclaimed pointers. Needs `&mut self`
    /// because it reads every record's private retired list.
    pub(crate) fn retired_len(&mut self) -> usize {
        self.records()
            .map(|rec| rec.retired.with_mut(|list| unsafe { (*list).len() }))
            .sum()
    }
}

impl Drop for Domain {
    fn drop(&mut self) {
        let mut cur = self.records.load(Ordering::Relaxed);
        while !cur.is_null() {
            // SAFETY: `&mut self` means no participant is alive, so every
            // record and every retired pointer is exclusively ours.
            let rec = unsafe { Box::from_raw(cur) };
            cur = rec.next;
            let retired = rec
                .retired
                .with_mut(|list| unsafe { std::mem::take(&mut *list) });
            for r in retired {
                // SAFETY: no hazards can exist without live participants.
                unsafe { r.reclaim() };
            }
        }
    }
}

/// Exclusive ownership of one [`Record`] for the guard's lifetime.
///
/// `Send` but deliberately `!Sync`: two threads sharing one participant would
/// race on its retired list and overwrite each other's hazard slots.
pub(crate) struct Participant<'d> {
    record: &'d Record,
    _not_sync: PhantomData<Cell<()>>,
}

impl<'d> Participant<'d> {
    fn new(record: &'d Record) -> Self {
        Self {
            record,
            _not_sync: PhantomData,
        }
    }

    /// Loads `src` and protects the result in `slot`, retrying until the
    /// announcement is known to have happened before any reclamation of it.
    pub(crate) fn protect<T>(&self, slot: usize, src: &AtomicPtr<T>) -> *mut T {
        let mut ptr = src.load(Ordering::Relaxed);
        loop {
            self.announce(slot, ptr);
            // Acquire pairs with the release that published `ptr`, making its
            // fields visible before we dereference it.
            let again = src.load(Ordering::Acquire);
            if again == ptr {
                return ptr;
            }
            ptr = again;
        }
    }

    /// Publishes `ptr` in `slot`. The caller must then validate that `ptr`
    /// is still reachable; only after that validation is it protected.
    pub(crate) fn announce<T>(&self, slot: usize, ptr: *mut T) {
        // Release matters even though the fence follows: a scanner whose
        // acquire load reads *this* value must also be ordered after our
        // accesses to whatever the slot protected before. A relaxed store
        // would end the release sequence of the earlier `clear`, leaving the
        // reclaimer free to race with those accesses (found by loom).
        self.record.hazards[slot].store(ptr.cast(), Ordering::Release);
        fence(Ordering::SeqCst);
    }

    /// Withdraws protection. Release orders our prior reads of the node before
    /// a reclaimer that observes the cleared slot frees it.
    pub(crate) fn clear(&self, slot: usize) {
        self.record.hazards[slot].store(ptr::null_mut(), Ordering::Release);
    }

    /// Hands an unlinked `Box<T>` to the domain for deferred destruction.
    ///
    /// # Safety
    /// `ptr` must come from `Box::<T>::into_raw`, must already be unreachable
    /// from the shared structure, and must be retired exactly once.
    pub(crate) unsafe fn retire<T: Reclaim>(&self, domain: &Domain, ptr: *mut T) {
        let len = self.record.retired.with_mut(|list| {
            // SAFETY: we own the record, so the list is exclusively ours.
            let list = unsafe { &mut *list };
            list.push(Retired {
                ptr: ptr.cast(),
                deleter: reclaim_erased::<T>,
            });
            list.len()
        });
        if len >= RECLAIM_THRESHOLD {
            self.scan(domain);
        }
    }

    /// Frees every retired pointer not named by any hazard slot.
    fn scan(&self, domain: &Domain) {
        // Pairs with the fence in `announce`; see the module docs.
        fence(Ordering::SeqCst);
        let mut protected: Vec<*mut u8> = domain
            .records()
            .flat_map(|rec| rec.hazards.iter())
            .map(|h| h.load(Ordering::Acquire))
            .filter(|p| !p.is_null())
            .collect();
        protected.sort_unstable();

        let reclaimable = self.record.retired.with_mut(|list| {
            // SAFETY: we own the record, so the list is exclusively ours.
            let list = unsafe { &mut *list };
            let (keep, free): (Vec<_>, Vec<_>) = list
                .drain(..)
                .partition(|r| protected.binary_search(&r.ptr).is_ok());
            *list = keep;
            free
        });
        for r in reclaimable {
            // SAFETY: retired ⇒ unreachable for new readers; absent from every
            // hazard slot after the fence ⇒ no existing reader holds it.
            unsafe { r.reclaim() };
        }
    }
}

impl Drop for Participant<'_> {
    fn drop(&mut self) {
        for slot in 0..SLOTS {
            self.clear(slot);
        }
        // Release hands the retired list to whichever thread claims this
        // record next (its Acquire CAS on `active`).
        self.record.active.store(false, Ordering::Release);
    }
}

#[cfg(all(test, not(loom)))]
mod tests {
    use super::*;
    use std::sync::atomic::AtomicUsize;
    use std::sync::Arc;

    /// Counts how many times instances are dropped.
    struct Tracked(Arc<AtomicUsize>);

    impl Drop for Tracked {
        fn drop(&mut self) {
            self.0.fetch_add(1, Ordering::SeqCst);
        }
    }

    impl Reclaim for Tracked {
        unsafe fn reclaim(ptr: *mut Self) {
            drop(unsafe { Box::from_raw(ptr) });
        }
    }

    fn retire_tracked(p: &Participant<'_>, d: &Domain, drops: &Arc<AtomicUsize>) -> *mut Tracked {
        let ptr = Box::into_raw(Box::new(Tracked(drops.clone())));
        unsafe { p.retire(d, ptr) };
        ptr
    }

    #[test]
    fn idle_records_are_reused() {
        let mut domain = Domain::new();
        let first = domain.participant().record as *const Record;
        let second = domain.participant().record as *const Record;
        assert_eq!(first, second, "a released record should be claimed again");
        assert_eq!(domain.records().count(), 1);
        assert_eq!(domain.retired_len(), 0);
    }

    #[test]
    fn concurrent_participants_get_distinct_records() {
        let domain = Domain::new();
        let a = domain.participant();
        let b = domain.participant();
        assert!(!ptr::eq(a.record, b.record));
        drop((a, b));
        assert_eq!(domain.records().count(), 2);
    }

    #[test]
    fn scan_frees_unprotected_and_keeps_protected() {
        let drops = Arc::new(AtomicUsize::new(0));
        let mut domain = Domain::new();
        let reader = domain.participant();
        let writer = domain.participant();

        let guarded = retire_tracked(&writer, &domain, &drops);
        let shared = AtomicPtr::new(guarded);
        assert_eq!(reader.protect(0, &shared), guarded);

        for _ in 1..RECLAIM_THRESHOLD {
            retire_tracked(&writer, &domain, &drops);
        }
        // The threshold scan freed everything except the protected node.
        assert_eq!(drops.load(Ordering::SeqCst), RECLAIM_THRESHOLD - 1);

        reader.clear(0);
        drop((reader, writer));
        assert_eq!(domain.retired_len(), 1);
        drop(domain);
        assert_eq!(drops.load(Ordering::SeqCst), RECLAIM_THRESHOLD);
    }

    #[test]
    fn dropping_domain_reclaims_everything() {
        let drops = Arc::new(AtomicUsize::new(0));
        let domain = Domain::new();
        {
            let p = domain.participant();
            for _ in 0..RECLAIM_THRESHOLD / 2 {
                retire_tracked(&p, &domain, &drops);
            }
        }
        assert_eq!(
            drops.load(Ordering::SeqCst),
            0,
            "below threshold, nothing freed yet"
        );
        drop(domain);
        assert_eq!(drops.load(Ordering::SeqCst), RECLAIM_THRESHOLD / 2);
    }
}
