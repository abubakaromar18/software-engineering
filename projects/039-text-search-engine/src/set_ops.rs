//! Merge operations over sorted, de-duplicated id lists.
//!
//! Intersection switches to galloping (exponential) search when one list is
//! much shorter than the other, turning O(n + m) into O(n log(m / n)). That
//! matters for queries like `+the_rare_term +a_common_term`.

use std::cmp::Ordering;

use crate::index::DocId;

/// When the longer list is at least this many times the shorter, gallop.
const GALLOP_RATIO: usize = 8;

/// Ids present in both `a` and `b`.
pub fn intersect(a: &[DocId], b: &[DocId]) -> Vec<DocId> {
    let (small, large) = if a.len() <= b.len() { (a, b) } else { (b, a) };
    let mut out = Vec::with_capacity(small.len());
    if small.is_empty() {
        return out;
    }
    if large.len() / small.len() >= GALLOP_RATIO {
        let mut cursor = 0;
        for &x in small {
            cursor = gallop(large, cursor, x);
            if cursor == large.len() {
                break;
            }
            if large[cursor] == x {
                out.push(x);
                cursor += 1;
            }
        }
    } else {
        let (mut i, mut j) = (0, 0);
        while i < small.len() && j < large.len() {
            match small[i].cmp(&large[j]) {
                Ordering::Less => i += 1,
                Ordering::Greater => j += 1,
                Ordering::Equal => {
                    out.push(small[i]);
                    i += 1;
                    j += 1;
                }
            }
        }
    }
    out
}

/// Ids present in either list.
pub fn union(a: &[DocId], b: &[DocId]) -> Vec<DocId> {
    let mut out = Vec::with_capacity(a.len() + b.len());
    let (mut i, mut j) = (0, 0);
    while i < a.len() && j < b.len() {
        match a[i].cmp(&b[j]) {
            Ordering::Less => {
                out.push(a[i]);
                i += 1;
            }
            Ordering::Greater => {
                out.push(b[j]);
                j += 1;
            }
            Ordering::Equal => {
                out.push(a[i]);
                i += 1;
                j += 1;
            }
        }
    }
    out.extend_from_slice(&a[i..]);
    out.extend_from_slice(&b[j..]);
    out
}

/// Ids in `a` that are not in `b`.
pub fn difference(a: &[DocId], b: &[DocId]) -> Vec<DocId> {
    let mut out = Vec::with_capacity(a.len());
    let mut j = 0;
    for &x in a {
        j = gallop(b, j, x);
        if j == b.len() || b[j] != x {
            out.push(x);
        }
    }
    out
}

/// Smallest index `i >= from` with `slice[i] >= target`, or `slice.len()`.
fn gallop(slice: &[DocId], from: usize, target: DocId) -> usize {
    if from >= slice.len() || slice[from] >= target {
        return from;
    }
    // Invariant: slice[lo] < target. Double the step until we overshoot.
    let mut lo = from;
    let mut step = 1;
    let hi = loop {
        let probe = lo + step;
        if probe >= slice.len() {
            break slice.len();
        }
        if slice[probe] >= target {
            break probe;
        }
        lo = probe;
        step *= 2;
    };
    lo + 1 + slice[lo + 1..hi].partition_point(|&v| v < target)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::BTreeSet;

    /// Tiny deterministic PRNG so the tests need no external crates.
    struct Lcg(u64);
    impl Lcg {
        fn next(&mut self) -> u64 {
            self.0 = self
                .0
                .wrapping_mul(6364136223846793005)
                .wrapping_add(1442695040888963407);
            self.0 >> 33
        }
        fn set(&mut self, len: usize, max: u64) -> BTreeSet<DocId> {
            (0..len).map(|_| (self.next() % max) as DocId).collect()
        }
    }

    #[test]
    fn matches_btreeset_reference_on_random_inputs() {
        let mut rng = Lcg(42);
        for round in 0..500 {
            // Mix similar sizes (merge path) and skewed sizes (gallop path).
            let (la, lb) = if round % 2 == 0 { (50, 60) } else { (3, 400) };
            let a = rng.set(la, 1000);
            let b = rng.set(lb, 1000);
            let av: Vec<_> = a.iter().copied().collect();
            let bv: Vec<_> = b.iter().copied().collect();
            assert_eq!(
                intersect(&av, &bv),
                a.intersection(&b).copied().collect::<Vec<_>>()
            );
            assert_eq!(union(&av, &bv), a.union(&b).copied().collect::<Vec<_>>());
            assert_eq!(
                difference(&av, &bv),
                a.difference(&b).copied().collect::<Vec<_>>()
            );
        }
    }

    #[test]
    fn gallop_finds_lower_bound() {
        let s = [1, 3, 5, 7, 9, 11, 13];
        assert_eq!(gallop(&s, 0, 0), 0);
        assert_eq!(gallop(&s, 0, 6), 3);
        assert_eq!(gallop(&s, 2, 13), 6);
        assert_eq!(gallop(&s, 0, 99), 7);
        assert_eq!(gallop(&[], 0, 1), 0);
    }
}
