//! Relevance scoring functions behind a common trait (strategy pattern).

use crate::error::{Error, Result};

/// Corpus-wide statistics that a scorer may need.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct CorpusStats {
    pub document_count: u32,
    pub average_document_length: f64,
}

/// Scores one query clause against one document.
///
/// * `tf` – occurrences of the term (or phrase) in the document
/// * `df` – number of documents containing the term (or phrase)
/// * `doc_len` – indexed length of the document
pub trait Scorer: Send + Sync {
    fn name(&self) -> &'static str;
    fn score(&self, tf: u32, df: u32, doc_len: u32, stats: &CorpusStats) -> f64;
}

/// Classic TF-IDF with sublinear term frequency and smoothed IDF:
/// `(1 + ln tf) * (1 + ln((N + 1) / (df + 1)))`.
///
/// No length normalisation, so long documents that mention a term many
/// times are favoured. That bias is exactly what BM25 corrects.
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct TfIdf;

impl Scorer for TfIdf {
    fn name(&self) -> &'static str {
        "tf-idf"
    }

    fn score(&self, tf: u32, df: u32, _doc_len: u32, stats: &CorpusStats) -> f64 {
        if tf == 0 {
            return 0.0;
        }
        let n = f64::from(stats.document_count);
        let idf = 1.0 + ((n + 1.0) / (f64::from(df) + 1.0)).ln();
        (1.0 + f64::from(tf).ln()) * idf
    }
}

/// Okapi BM25 with Lucene's always-positive IDF.
///
/// `k1` controls term-frequency saturation (each extra occurrence helps
/// less); `b` controls how strongly scores are normalised by document length.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Bm25 {
    k1: f64,
    b: f64,
}

impl Default for Bm25 {
    fn default() -> Self {
        Self { k1: 1.2, b: 0.75 }
    }
}

impl Bm25 {
    /// Validates the parameters: `k1 >= 0` and `0 <= b <= 1`.
    pub fn new(k1: f64, b: f64) -> Result<Self> {
        if !k1.is_finite() || k1 < 0.0 {
            return Err(Error::InvalidParameter(format!(
                "k1 must be a non-negative number, got {k1}"
            )));
        }
        if !(0.0..=1.0).contains(&b) {
            return Err(Error::InvalidParameter(format!(
                "b must be between 0 and 1, got {b}"
            )));
        }
        Ok(Self { k1, b })
    }

    pub fn k1(&self) -> f64 {
        self.k1
    }

    pub fn b(&self) -> f64 {
        self.b
    }
}

impl Scorer for Bm25 {
    fn name(&self) -> &'static str {
        "bm25"
    }

    fn score(&self, tf: u32, df: u32, doc_len: u32, stats: &CorpusStats) -> f64 {
        if tf == 0 {
            return 0.0;
        }
        let n = f64::from(stats.document_count);
        let df = f64::from(df);
        let idf = (1.0 + (n - df + 0.5) / (df + 0.5)).ln();
        let tf = f64::from(tf);
        let avg = if stats.average_document_length > 0.0 {
            stats.average_document_length
        } else {
            1.0
        };
        let norm = 1.0 - self.b + self.b * f64::from(doc_len) / avg;
        idf * tf * (self.k1 + 1.0) / (tf + self.k1 * norm)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const STATS: CorpusStats = CorpusStats {
        document_count: 100,
        average_document_length: 50.0,
    };

    #[test]
    fn rarer_terms_score_higher() {
        for scorer in [&TfIdf as &dyn Scorer, &Bm25::default()] {
            let rare = scorer.score(1, 2, 50, &STATS);
            let common = scorer.score(1, 80, 50, &STATS);
            assert!(rare > common, "{}", scorer.name());
        }
    }

    #[test]
    fn bm25_saturates_term_frequency() {
        let bm25 = Bm25::default();
        let gain_low = bm25.score(2, 10, 50, &STATS) - bm25.score(1, 10, 50, &STATS);
        let gain_high = bm25.score(21, 10, 50, &STATS) - bm25.score(20, 10, 50, &STATS);
        assert!(gain_low > 10.0 * gain_high);
        // Upper bound is idf * (k1 + 1).
        let idf = (1.0f64 + (100.0 - 10.0 + 0.5) / 10.5).ln();
        assert!(bm25.score(10_000, 10, 50, &STATS) < idf * 2.2);
    }

    #[test]
    fn bm25_penalises_long_documents_unless_b_is_zero() {
        let bm25 = Bm25::default();
        assert!(bm25.score(3, 10, 20, &STATS) > bm25.score(3, 10, 200, &STATS));
        let flat = Bm25::new(1.2, 0.0).unwrap();
        assert_eq!(
            flat.score(3, 10, 20, &STATS),
            flat.score(3, 10, 200, &STATS)
        );
    }

    #[test]
    fn idf_is_never_negative() {
        assert!(Bm25::default().score(1, 100, 50, &STATS) > 0.0);
        assert!(TfIdf.score(1, 100, 50, &STATS) > 0.0);
    }

    #[test]
    fn rejects_bad_parameters() {
        assert!(Bm25::new(-1.0, 0.5).is_err());
        assert!(Bm25::new(1.2, 1.5).is_err());
        assert!(Bm25::new(f64::NAN, 0.5).is_err());
        assert!(Bm25::new(0.0, 1.0).is_ok());
    }
}
