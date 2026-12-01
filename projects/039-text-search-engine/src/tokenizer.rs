//! Text analysis: turning raw text into normalised, positioned terms.
//!
//! The same [`Analyzer`] must be used at index time and at query time,
//! otherwise "Indexing" in a document and "indexed" in a query would never
//! meet. That is why the analyzer configuration is persisted with the index.

use std::collections::HashSet;

/// One indexed term and where it came from in the source text.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Token {
    /// The normalised (lower-cased, optionally stemmed) term.
    pub term: String,
    /// Word position in the text. Stopwords consume a position even though
    /// they are not emitted, so phrase offsets survive stopword removal.
    pub position: u32,
    /// Byte offset of the first byte of the original word.
    pub start: usize,
    /// Byte offset one past the last byte of the original word.
    pub end: usize,
}

/// Lucene's classic English stopword list.
const ENGLISH_STOPWORDS: &[&str] = &[
    "a", "an", "and", "are", "as", "at", "be", "but", "by", "for", "if", "in", "into", "is", "it",
    "no", "not", "of", "on", "or", "such", "that", "the", "their", "then", "there", "these",
    "they", "this", "to", "was", "will", "with",
];

/// Splits text into words, lower-cases them, drops stopwords and stems.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Analyzer {
    stopwords: HashSet<String>,
    stemming: bool,
}

impl Default for Analyzer {
    fn default() -> Self {
        Self::english()
    }
}

impl Analyzer {
    /// Builds an analyzer with a custom stopword list.
    pub fn new<I, S>(stopwords: I, stemming: bool) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        Self {
            stopwords: stopwords
                .into_iter()
                .map(|s| s.into().to_lowercase())
                .collect(),
            stemming,
        }
    }

    /// English stopwords with light suffix stemming.
    pub fn english() -> Self {
        Self::new(ENGLISH_STOPWORDS.iter().copied(), true)
    }

    /// Whether terms are stemmed.
    pub fn stemming(&self) -> bool {
        self.stemming
    }

    /// The stopwords in sorted order (sorted so serialisation is deterministic).
    pub fn stopwords_sorted(&self) -> Vec<&str> {
        let mut words: Vec<&str> = self.stopwords.iter().map(String::as_str).collect();
        words.sort_unstable();
        words
    }

    /// Analyses `text` into the terms that should be indexed or searched.
    pub fn analyze(&self, text: &str) -> Vec<Token> {
        let mut tokens = Vec::new();
        for (position, (start, end)) in word_spans(text).into_iter().enumerate() {
            if let Some(term) = self.normalize(&text[start..end]) {
                tokens.push(Token {
                    term,
                    // Saturate rather than wrap on absurdly long inputs.
                    position: u32::try_from(position).unwrap_or(u32::MAX),
                    start,
                    end,
                });
            }
        }
        tokens
    }

    /// Normalises one raw word, returning `None` if it should not be indexed.
    fn normalize(&self, raw: &str) -> Option<String> {
        let mut word = raw.to_lowercase().replace('\u{2019}', "'");
        if let Some(stripped) = word.strip_suffix("'s") {
            word.truncate(stripped.len());
        }
        word.retain(|c| c != '\'');
        if word.is_empty() || self.stopwords.contains(&word) {
            return None;
        }
        Some(if self.stemming {
            light_stem(&word)
        } else {
            word
        })
    }
}

fn is_apostrophe(c: char) -> bool {
    c == '\'' || c == '\u{2019}'
}

fn is_word_char(c: char) -> bool {
    c.is_alphanumeric() || is_apostrophe(c)
}

/// Byte spans of maximal runs of word characters, with leading/trailing
/// apostrophes trimmed (so quoted 'words' don't keep their quotes).
fn word_spans(text: &str) -> Vec<(usize, usize)> {
    let mut spans = Vec::new();
    let mut start = None;
    for (i, c) in text.char_indices() {
        if is_word_char(c) {
            start.get_or_insert(i);
        } else if let Some(s) = start.take() {
            push_trimmed(text, s, i, &mut spans);
        }
    }
    if let Some(s) = start {
        push_trimmed(text, s, text.len(), &mut spans);
    }
    spans
}

fn push_trimmed(text: &str, start: usize, end: usize, spans: &mut Vec<(usize, usize)>) {
    let slice = &text[start..end];
    let leading = slice.len() - slice.trim_start_matches(is_apostrophe).len();
    let trimmed = slice.trim_matches(is_apostrophe);
    if !trimmed.is_empty() {
        let s = start + leading;
        spans.push((s, s + trimmed.len()));
    }
}

/// A deliberately small English suffix stripper.
///
/// It handles plurals and `-ing`/`-ed` verb forms, which covers most of the
/// recall gain of a full Porter stemmer at a fraction of the complexity.
/// Correct linguistics matters less than consistency: index and query terms
/// go through the same function, so they always agree.
pub fn light_stem(word: &str) -> String {
    if !word.is_ascii() || word.len() <= 3 {
        return word.to_string();
    }
    let mut w = word.to_string();

    // Plurals.
    if w.ends_with("ies") && w.len() > 4 {
        w.truncate(w.len() - 3);
        w.push('y');
    } else if w.ends_with("sses")
        || w.ends_with("xes")
        || w.ends_with("ches")
        || w.ends_with("shes")
    {
        w.truncate(w.len() - 2);
    } else if w.ends_with('s') && !w.ends_with("ss") && !w.ends_with("us") && !w.ends_with("is") {
        w.pop();
    }

    // Verb forms.
    for suffix in ["ing", "ed"] {
        if let Some(stem) = w.strip_suffix(suffix) {
            if stem.len() >= 3 && stem.bytes().any(is_vowel) {
                let mut stem = stem.to_string();
                if ends_with_undoublable_pair(&stem) {
                    stem.pop(); // "running" -> "runn" -> "run"
                }
                w = stem;
            }
            break;
        }
    }
    w
}

fn is_vowel(b: u8) -> bool {
    matches!(b, b'a' | b'e' | b'i' | b'o' | b'u' | b'y')
}

fn ends_with_undoublable_pair(s: &str) -> bool {
    let b = s.as_bytes();
    let n = b.len();
    n >= 2 && b[n - 1] == b[n - 2] && !is_vowel(b[n - 1]) && !matches!(b[n - 1], b'l' | b's' | b'z')
}

#[cfg(test)]
mod tests {
    use super::*;

    fn terms(text: &str) -> Vec<String> {
        Analyzer::english()
            .analyze(text)
            .into_iter()
            .map(|t| t.term)
            .collect()
    }

    #[test]
    fn lowercases_splits_and_drops_stopwords() {
        assert_eq!(terms("The Quick, brown FOX!"), ["quick", "brown", "fox"]);
    }

    #[test]
    fn stopwords_still_consume_positions() {
        let tokens = Analyzer::english().analyze("university of chicago");
        let positions: Vec<u32> = tokens.iter().map(|t| t.position).collect();
        assert_eq!(positions, [0, 2]);
    }

    #[test]
    fn byte_spans_point_at_the_original_word() {
        let text = "Hello, wörld";
        let tokens = Analyzer::english().analyze(text);
        assert_eq!(&text[tokens[1].start..tokens[1].end], "wörld");
    }

    #[test]
    fn handles_apostrophes_and_possessives() {
        assert_eq!(terms("Omar's 'search' don't"), ["omar", "search", "dont"]);
        assert_eq!(terms("Omar\u{2019}s"), ["omar"]);
    }

    #[test]
    fn stemmer_conflates_common_forms() {
        for (word, stem) in [
            ("queries", "query"),
            ("indexes", "index"),
            ("indexing", "index"),
            ("indexed", "index"),
            ("ranking", "rank"),
            ("running", "run"),
            ("classes", "class"),
            ("process", "process"),
            ("analysis", "analysis"),
            ("cat", "cat"),
        ] {
            assert_eq!(light_stem(word), stem, "stem of {word}");
        }
    }

    #[test]
    fn stemming_can_be_disabled() {
        let analyzer = Analyzer::new(Vec::<String>::new(), false);
        let t: Vec<String> = analyzer
            .analyze("the queries")
            .into_iter()
            .map(|t| t.term)
            .collect();
        assert_eq!(t, ["the", "queries"]);
    }

    #[test]
    fn empty_and_punctuation_only_input() {
        assert!(terms("").is_empty());
        assert!(terms(" ... -- '' ").is_empty());
    }
}
