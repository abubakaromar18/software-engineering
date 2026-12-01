//! The inverted index: term -> sorted posting list of (document, positions).

use std::collections::{BTreeMap, HashMap, HashSet};

use crate::error::{Error, Result};
use crate::tokenizer::Analyzer;

/// Dense, monotonically assigned document identifier.
pub type DocId = u32;

/// One document's occurrences of a term.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Posting {
    pub doc: DocId,
    /// Strictly increasing word positions of the term inside the document.
    pub positions: Vec<u32>,
}

impl Posting {
    /// Term frequency: how often the term occurs in this document.
    pub fn term_frequency(&self) -> u32 {
        u32::try_from(self.positions.len()).unwrap_or(u32::MAX)
    }
}

/// A stored document. The body is kept so results can show snippets and so
/// a document can be removed without a forward index.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Document {
    pub id: DocId,
    pub name: String,
    pub body: String,
    /// Number of indexed (non-stopword) tokens; used for length normalisation.
    pub length: u32,
}

/// A positional inverted index.
///
/// Invariants (checked when loading from disk, maintained by every mutator):
/// * every posting list is sorted by strictly increasing `DocId` and non-empty;
/// * every posting refers to a stored document;
/// * `total_length` is the sum of all document lengths.
#[derive(Debug, Clone, PartialEq)]
pub struct InvertedIndex {
    analyzer: Analyzer,
    postings: HashMap<String, Vec<Posting>>,
    docs: BTreeMap<DocId, Document>,
    ids_by_name: HashMap<String, DocId>,
    next_id: DocId,
    total_length: u64,
}

impl Default for InvertedIndex {
    fn default() -> Self {
        Self::new(Analyzer::english())
    }
}

impl InvertedIndex {
    /// Creates an empty index that analyses text with `analyzer`.
    pub fn new(analyzer: Analyzer) -> Self {
        Self {
            analyzer,
            postings: HashMap::new(),
            docs: BTreeMap::new(),
            ids_by_name: HashMap::new(),
            next_id: 0,
            total_length: 0,
        }
    }

    /// Analyses and indexes a document, returning its id.
    ///
    /// Ids only ever increase, so appending to each posting list keeps it
    /// sorted without any extra work.
    pub fn add_document(
        &mut self,
        name: impl Into<String>,
        body: impl Into<String>,
    ) -> Result<DocId> {
        let name = name.into();
        let body = body.into();
        if self.ids_by_name.contains_key(&name) {
            return Err(Error::DuplicateDocument(name));
        }
        let id = self.next_id;
        let next_id = id.checked_add(1).ok_or(Error::IndexFull)?;

        let tokens = self.analyzer.analyze(&body);
        let length = u32::try_from(tokens.len()).map_err(|_| Error::IndexFull)?;
        let mut by_term: HashMap<String, Vec<u32>> = HashMap::new();
        for token in tokens {
            by_term.entry(token.term).or_default().push(token.position);
        }
        for (term, positions) in by_term {
            self.postings
                .entry(term)
                .or_default()
                .push(Posting { doc: id, positions });
        }

        self.next_id = next_id;
        self.total_length += u64::from(length);
        self.ids_by_name.insert(name.clone(), id);
        self.docs.insert(
            id,
            Document {
                id,
                name,
                body,
                length,
            },
        );
        Ok(id)
    }

    /// Removes a document by name, returning it if it was present.
    pub fn remove_document(&mut self, name: &str) -> Option<Document> {
        let id = self.ids_by_name.remove(name)?;
        let doc = self
            .docs
            .remove(&id)
            .expect("name and id maps are kept in sync");
        let terms: HashSet<String> = self
            .analyzer
            .analyze(&doc.body)
            .into_iter()
            .map(|t| t.term)
            .collect();
        for term in terms {
            if let Some(list) = self.postings.get_mut(&term) {
                if let Ok(i) = list.binary_search_by_key(&id, |p| p.doc) {
                    list.remove(i);
                }
                if list.is_empty() {
                    self.postings.remove(&term);
                }
            }
        }
        self.total_length -= u64::from(doc.length);
        Some(doc)
    }

    /// The posting list for an already-analysed term (empty if unknown).
    pub fn postings(&self, term: &str) -> &[Posting] {
        self.postings.get(term).map_or(&[], Vec::as_slice)
    }

    /// Number of documents containing `term`.
    pub fn document_frequency(&self, term: &str) -> usize {
        self.postings(term).len()
    }

    pub fn document(&self, id: DocId) -> Option<&Document> {
        self.docs.get(&id)
    }

    pub fn document_by_name(&self, name: &str) -> Option<&Document> {
        self.ids_by_name.get(name).and_then(|id| self.docs.get(id))
    }

    /// All documents in id order.
    pub fn documents(&self) -> impl Iterator<Item = &Document> {
        self.docs.values()
    }

    /// Number of documents.
    pub fn len(&self) -> usize {
        self.docs.len()
    }

    pub fn is_empty(&self) -> bool {
        self.docs.is_empty()
    }

    /// Number of distinct terms in the vocabulary.
    pub fn term_count(&self) -> usize {
        self.postings.len()
    }

    /// Iterates over `(term, posting list)` pairs in arbitrary order.
    pub fn terms(&self) -> impl Iterator<Item = (&str, &[Posting])> {
        self.postings
            .iter()
            .map(|(t, p)| (t.as_str(), p.as_slice()))
    }

    /// Mean indexed length of a document (0 for an empty index).
    pub fn average_document_length(&self) -> f64 {
        if self.docs.is_empty() {
            0.0
        } else {
            self.total_length as f64 / self.docs.len() as f64
        }
    }

    pub fn analyzer(&self) -> &Analyzer {
        &self.analyzer
    }

    pub(crate) fn next_id(&self) -> DocId {
        self.next_id
    }

    /// Reassembles an index from decoded parts, validating every invariant
    /// so a corrupt file can never produce an index that panics later.
    pub(crate) fn from_parts(
        analyzer: Analyzer,
        documents: Vec<Document>,
        postings: HashMap<String, Vec<Posting>>,
        next_id: DocId,
    ) -> Result<Self> {
        let corrupt = |msg: String| Err(Error::CorruptIndex(msg));
        let mut docs = BTreeMap::new();
        let mut ids_by_name = HashMap::new();
        let mut total_length = 0u64;
        for doc in documents {
            if doc.id >= next_id {
                return corrupt(format!(
                    "document id {} is not below next id {next_id}",
                    doc.id
                ));
            }
            if ids_by_name.insert(doc.name.clone(), doc.id).is_some() {
                return corrupt(format!("duplicate document name '{}'", doc.name));
            }
            total_length += u64::from(doc.length);
            if docs.insert(doc.id, doc).is_some() {
                return corrupt("duplicate document id".into());
            }
        }
        for (term, list) in &postings {
            if list.is_empty() {
                return corrupt(format!("empty posting list for '{term}'"));
            }
            for (i, posting) in list.iter().enumerate() {
                if i > 0 && list[i - 1].doc >= posting.doc {
                    return corrupt(format!("posting list for '{term}' is not strictly sorted"));
                }
                if !docs.contains_key(&posting.doc) {
                    return corrupt(format!(
                        "'{term}' references missing document {}",
                        posting.doc
                    ));
                }
                if posting.positions.is_empty()
                    || posting.positions.windows(2).any(|w| w[0] >= w[1])
                {
                    return corrupt(format!(
                        "invalid positions for '{term}' in doc {}",
                        posting.doc
                    ));
                }
            }
        }
        Ok(Self {
            analyzer,
            postings,
            docs,
            ids_by_name,
            next_id,
            total_length,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn indexes_positions_per_document() {
        let mut index = InvertedIndex::default();
        let a = index
            .add_document("a", "rust is fast and rust is safe")
            .unwrap();
        let b = index.add_document("b", "python is friendly").unwrap();
        assert_eq!(
            index.postings("rust"),
            [Posting {
                doc: a,
                positions: vec![0, 4]
            }]
        );
        assert_eq!(index.document_frequency("friendly"), 1);
        assert_eq!(index.document(b).unwrap().length, 2);
        assert_eq!(index.len(), 2);
        assert!((index.average_document_length() - 3.0).abs() < 1e-9);
    }

    #[test]
    fn rejects_duplicate_names() {
        let mut index = InvertedIndex::default();
        index.add_document("a", "x").unwrap();
        assert!(matches!(
            index.add_document("a", "y"),
            Err(Error::DuplicateDocument(_))
        ));
    }

    #[test]
    fn removal_cleans_up_postings_and_stats() {
        let mut index = InvertedIndex::default();
        index.add_document("a", "common alpha").unwrap();
        index.add_document("b", "common beta").unwrap();
        let removed = index.remove_document("a").unwrap();
        assert_eq!(removed.name, "a");
        assert!(index.postings("alpha").is_empty());
        assert_eq!(index.document_frequency("common"), 1);
        assert_eq!(index.term_count(), 2);
        assert!((index.average_document_length() - 2.0).abs() < 1e-9);
        assert!(index.remove_document("a").is_none());
        // The name can be reused; ids are never reused.
        let id = index.add_document("a", "gamma").unwrap();
        assert_eq!(id, 2);
    }

    #[test]
    fn from_parts_rejects_dangling_postings() {
        let mut postings = HashMap::new();
        postings.insert(
            "x".to_string(),
            vec![Posting {
                doc: 7,
                positions: vec![0],
            }],
        );
        let result = InvertedIndex::from_parts(Analyzer::english(), vec![], postings, 10);
        assert!(matches!(result, Err(Error::CorruptIndex(_))));
    }
}
