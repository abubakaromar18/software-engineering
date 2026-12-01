//! Query language and parser.
//!
//! ```text
//! query   := clause*
//! clause  := ['+' | '-'] (word | '"' phrase '"')
//! ```
//!
//! * `word`   – optional term: documents matching more optional terms rank higher
//! * `+word`  – required: every result must contain it
//! * `-word`  – excluded: no result may contain it
//! * `"a b"`  – phrase: terms must appear adjacently and in order
//!
//! Clause text goes through the index's [`Analyzer`], so queries are
//! lower-cased, stemmed and stopword-filtered exactly like documents.

use std::collections::BTreeSet;

use crate::error::{Error, Result};
use crate::tokenizer::Analyzer;

/// How a clause participates in matching.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Occur {
    Should,
    Must,
    MustNot,
}

/// One term of a phrase and its position relative to the phrase start.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PhraseTerm {
    pub term: String,
    pub offset: u32,
}

/// What a clause matches.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Matcher {
    Term(String),
    /// At least two terms; the first always has offset 0.
    Phrase(Vec<PhraseTerm>),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Clause {
    pub occur: Occur,
    pub matcher: Matcher,
}

/// A parsed query. Guaranteed to contain at least one non-excluded clause.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Query {
    pub clauses: Vec<Clause>,
}

impl Query {
    /// Parses `input` using `analyzer` for term normalisation.
    pub fn parse(input: &str, analyzer: &Analyzer) -> Result<Self> {
        let mut clauses = Vec::new();
        let mut rest = input;

        loop {
            let trimmed = rest.trim_start();
            if trimmed.is_empty() {
                break;
            }
            let clause_start = input.len() - trimmed.len();
            let (occur, after_op) = match trimmed.as_bytes()[0] {
                b'+' => (Occur::Must, &trimmed[1..]),
                b'-' => (Occur::MustNot, &trimmed[1..]),
                _ => (Occur::Should, trimmed),
            };
            if after_op.is_empty() || after_op.starts_with(char::is_whitespace) {
                return Err(parse_error(
                    clause_start,
                    "operator must be followed by a term or phrase",
                ));
            }

            let text;
            if let Some(body) = after_op.strip_prefix('"') {
                let close = body.find('"').ok_or_else(|| {
                    parse_error(input.len() - after_op.len(), "unterminated phrase")
                })?;
                text = &body[..close];
                rest = &body[close + 1..];
            } else {
                let end = after_op.find(char::is_whitespace).unwrap_or(after_op.len());
                text = &after_op[..end];
                rest = &after_op[end..];
            }

            if let Some(matcher) = matcher_for(text, analyzer) {
                clauses.push(Clause { occur, matcher });
            }
        }

        if !clauses.iter().any(|c| c.occur != Occur::MustNot) {
            let message = if clauses.is_empty() {
                "query contains no searchable terms"
            } else {
                "query needs at least one term that is not excluded"
            };
            return Err(parse_error(0, message));
        }
        Ok(Self { clauses })
    }

    /// Terms from non-excluded clauses, e.g. for highlighting.
    pub fn positive_terms(&self) -> BTreeSet<&str> {
        let mut terms = BTreeSet::new();
        for clause in self.clauses.iter().filter(|c| c.occur != Occur::MustNot) {
            match &clause.matcher {
                Matcher::Term(t) => {
                    terms.insert(t.as_str());
                }
                Matcher::Phrase(parts) => terms.extend(parts.iter().map(|p| p.term.as_str())),
            }
        }
        terms
    }
}

/// Analyses clause text. A single word that splits into several tokens
/// (e.g. "e-mail") becomes a phrase, like Lucene does.
fn matcher_for(text: &str, analyzer: &Analyzer) -> Option<Matcher> {
    let tokens = analyzer.analyze(text);
    match tokens.as_slice() {
        [] => None, // only stopwords or punctuation
        [single] => Some(Matcher::Term(single.term.clone())),
        [first, ..] => Some(Matcher::Phrase(
            tokens
                .iter()
                .map(|t| PhraseTerm {
                    term: t.term.clone(),
                    offset: t.position - first.position,
                })
                .collect(),
        )),
    }
}

fn parse_error(position: usize, message: &str) -> Error {
    Error::QueryParse {
        position,
        message: message.to_string(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn parse(q: &str) -> Result<Query> {
        Query::parse(q, &Analyzer::english())
    }

    fn term(occur: Occur, t: &str) -> Clause {
        Clause {
            occur,
            matcher: Matcher::Term(t.into()),
        }
    }

    #[test]
    fn parses_operators_and_normalises_terms() {
        let q = parse("Ranking +Indexes -python").unwrap();
        assert_eq!(
            q.clauses,
            [
                term(Occur::Should, "rank"),
                term(Occur::Must, "index"),
                term(Occur::MustNot, "python")
            ]
        );
    }

    #[test]
    fn phrases_keep_offsets_across_stopwords() {
        let q = parse("+\"University of Chicago\"").unwrap();
        assert_eq!(
            q.clauses,
            [Clause {
                occur: Occur::Must,
                matcher: Matcher::Phrase(vec![
                    PhraseTerm {
                        term: "university".into(),
                        offset: 0
                    },
                    PhraseTerm {
                        term: "chicago".into(),
                        offset: 2
                    },
                ]),
            }]
        );
    }

    #[test]
    fn hyphenated_word_becomes_phrase() {
        let q = parse("e-mail").unwrap();
        assert!(matches!(&q.clauses[0].matcher, Matcher::Phrase(p) if p.len() == 2));
    }

    #[test]
    fn stopword_only_clauses_are_dropped() {
        let q = parse("the search").unwrap();
        assert_eq!(q.clauses, [term(Occur::Should, "search")]);
    }

    #[test]
    fn reports_errors_with_positions() {
        let err = |q| match parse(q) {
            Err(Error::QueryParse { position, message }) => (position, message),
            other => panic!("expected parse error for {q:?}, got {other:?}"),
        };
        assert_eq!(err("rust \"open phrase").0, 5);
        assert!(err("rust \"open phrase").1.contains("unterminated"));
        assert_eq!(err("rust + x").0, 5);
        assert!(err("the of").1.contains("no searchable terms"));
        assert!(err("-rust").1.contains("not excluded"));
        assert!(err("   ").1.contains("no searchable terms"));
    }

    #[test]
    fn positive_terms_skip_exclusions() {
        let q = parse("alpha \"beta gamma\" -delta").unwrap();
        assert_eq!(
            q.positive_terms().into_iter().collect::<Vec<_>>(),
            ["alpha", "beta", "gamma"]
        );
    }
}
