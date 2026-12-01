//! Query execution: candidate selection, phrase matching, scoring, top-k.

use std::cmp::Ordering;
use std::collections::BinaryHeap;

use crate::index::{DocId, InvertedIndex, Posting};
use crate::query::{Matcher, Occur, PhraseTerm, Query};
use crate::scoring::{CorpusStats, Scorer};
use crate::set_ops;

/// One ranked result.
#[derive(Debug, Clone, PartialEq)]
pub struct Hit {
    pub doc: DocId,
    pub name: String,
    pub score: f64,
}

/// Documents matched by one clause, sorted by id, with match frequencies.
type Matches = Vec<(DocId, u32)>;

/// Executes queries against an index with a pluggable scorer.
pub struct Searcher<'a> {
    index: &'a InvertedIndex,
    scorer: &'a dyn Scorer,
}

impl std::fmt::Debug for Searcher<'_> {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Searcher")
            .field("documents", &self.index.len())
            .field("scorer", &self.scorer.name())
            .finish()
    }
}

impl<'a> Searcher<'a> {
    pub fn new(index: &'a InvertedIndex, scorer: &'a dyn Scorer) -> Self {
        Self { index, scorer }
    }

    /// Returns up to `limit` hits, best first. Ties are broken by document
    /// id so results are fully deterministic.
    ///
    /// Semantics: if any clause is required, results are the intersection of
    /// all required clauses; otherwise the union of optional clauses.
    /// Excluded clauses are then subtracted. Every non-excluded clause that
    /// a candidate matches contributes to its score.
    pub fn search(&self, query: &Query, limit: usize) -> Vec<Hit> {
        if limit == 0 || self.index.is_empty() {
            return Vec::new();
        }
        let evaluated: Vec<(Occur, Matches)> = query
            .clauses
            .iter()
            .map(|c| (c.occur, self.evaluate(&c.matcher)))
            .collect();
        let candidates = candidates(&evaluated);
        if candidates.is_empty() {
            return Vec::new();
        }

        let stats = CorpusStats {
            document_count: u32::try_from(self.index.len()).unwrap_or(u32::MAX),
            average_document_length: self.index.average_document_length(),
        };
        let mut scores = vec![0.0f64; candidates.len()];
        for (_, matches) in evaluated
            .iter()
            .filter(|(occur, _)| *occur != Occur::MustNot)
        {
            let df = u32::try_from(matches.len()).unwrap_or(u32::MAX);
            // Both lists are sorted by id: a linear merge-join scores them.
            let (mut i, mut j) = (0, 0);
            while i < candidates.len() && j < matches.len() {
                match candidates[i].cmp(&matches[j].0) {
                    Ordering::Less => i += 1,
                    Ordering::Greater => j += 1,
                    Ordering::Equal => {
                        let doc_len = self.index.document(candidates[i]).map_or(0, |d| d.length);
                        scores[i] += self.scorer.score(matches[j].1, df, doc_len, &stats);
                        i += 1;
                        j += 1;
                    }
                }
            }
        }

        top_k(&candidates, &scores, limit)
            .into_iter()
            .map(|r| Hit {
                doc: r.doc,
                name: self
                    .index
                    .document(r.doc)
                    .map(|d| d.name.clone())
                    .unwrap_or_default(),
                score: r.score,
            })
            .collect()
    }

    fn evaluate(&self, matcher: &Matcher) -> Matches {
        match matcher {
            Matcher::Term(term) => self
                .index
                .postings(term)
                .iter()
                .map(|p| (p.doc, p.term_frequency()))
                .collect(),
            Matcher::Phrase(terms) => self.phrase_matches(terms),
        }
    }

    /// Finds documents containing the phrase and how often it occurs.
    fn phrase_matches(&self, terms: &[PhraseTerm]) -> Matches {
        let mut lists: Vec<&[Posting]> =
            terms.iter().map(|t| self.index.postings(&t.term)).collect();
        if lists.iter().any(|l| l.is_empty()) {
            return Vec::new();
        }
        // Intersect shortest-first so the working set shrinks fastest.
        let mut by_size: Vec<&[Posting]> = lists.clone();
        by_size.sort_by_key(|l| l.len());
        let mut common = doc_ids(by_size[0]);
        for list in &by_size[1..] {
            common = set_ops::intersect(&common, &doc_ids(list));
            if common.is_empty() {
                return Vec::new();
            }
        }

        let mut out = Vec::new();
        let mut positions: Vec<&[u32]> = Vec::with_capacity(lists.len());
        for doc in common {
            positions.clear();
            for list in &mut lists {
                let current: &[Posting] = list;
                let i = current
                    .binary_search_by_key(&doc, |p| p.doc)
                    .expect("doc is in the intersection");
                positions.push(&current[i].positions);
                // Later docs have larger ids, so drop what we've passed.
                *list = &current[i..];
            }
            let freq = phrase_frequency(&positions, terms);
            if freq > 0 {
                out.push((doc, freq));
            }
        }
        out
    }
}

fn doc_ids(list: &[Posting]) -> Vec<DocId> {
    list.iter().map(|p| p.doc).collect()
}

/// Counts phrase occurrences: anchor on each position of the first term and
/// check every other term sits at `anchor + offset`.
fn phrase_frequency(positions: &[&[u32]], terms: &[PhraseTerm]) -> u32 {
    let mut count = 0;
    'anchor: for &start in positions[0] {
        for (pos, term) in positions.iter().zip(terms).skip(1) {
            let Some(wanted) = start.checked_add(term.offset) else {
                continue 'anchor;
            };
            if pos.binary_search(&wanted).is_err() {
                continue 'anchor;
            }
        }
        count += 1;
    }
    count
}

fn candidates(evaluated: &[(Occur, Matches)]) -> Vec<DocId> {
    let ids = |occur: Occur| -> Vec<Vec<DocId>> {
        evaluated
            .iter()
            .filter(|(o, _)| *o == occur)
            .map(|(_, m)| m.iter().map(|&(d, _)| d).collect())
            .collect()
    };
    let mut required = ids(Occur::Must);
    let set = if required.is_empty() {
        ids(Occur::Should)
            .iter()
            .fold(Vec::new(), |acc, l| set_ops::union(&acc, l))
    } else {
        required.sort_by_key(Vec::len);
        let mut iter = required.into_iter();
        let first = iter.next().unwrap_or_default();
        iter.fold(first, |acc, l| set_ops::intersect(&acc, &l))
    };
    let excluded = ids(Occur::MustNot)
        .iter()
        .fold(Vec::new(), |acc, l| set_ops::union(&acc, l));
    set_ops::difference(&set, &excluded)
}

/// Heap entry ordered so the *worst* hit is the maximum: the heap's top is
/// the one to evict when it grows past `k`.
#[derive(Debug, Clone, Copy, PartialEq)]
struct Ranked {
    score: f64,
    doc: DocId,
}

impl Eq for Ranked {}

impl Ord for Ranked {
    fn cmp(&self, other: &Self) -> Ordering {
        // Higher score sorts first ("less"); ties go to the lower id.
        other
            .score
            .total_cmp(&self.score)
            .then(self.doc.cmp(&other.doc))
    }
}

impl PartialOrd for Ranked {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

/// Selects the best `k` in O(n log k) rather than sorting all n candidates.
fn top_k(docs: &[DocId], scores: &[f64], k: usize) -> Vec<Ranked> {
    let mut heap = BinaryHeap::with_capacity(k.min(docs.len()).saturating_add(1));
    for (&doc, &score) in docs.iter().zip(scores) {
        heap.push(Ranked { score, doc });
        if heap.len() > k {
            heap.pop();
        }
    }
    heap.into_sorted_vec()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn top_k_keeps_best_with_deterministic_ties() {
        let docs = [0, 1, 2, 3, 4];
        let scores = [1.0, 5.0, 3.0, 5.0, 0.5];
        let ranked = top_k(&docs, &scores, 3);
        let ids: Vec<DocId> = ranked.iter().map(|r| r.doc).collect();
        assert_eq!(ids, [1, 3, 2]);
    }

    #[test]
    fn phrase_frequency_counts_every_occurrence() {
        let terms = [
            PhraseTerm {
                term: "a".into(),
                offset: 0,
            },
            PhraseTerm {
                term: "b".into(),
                offset: 1,
            },
        ];
        let a: &[u32] = &[0, 5, 9];
        let b: &[u32] = &[1, 6, 7];
        assert_eq!(phrase_frequency(&[a, b], &terms), 2);
    }
}
