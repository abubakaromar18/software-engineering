//! Result snippets: the densest window of query terms, with highlights.

use std::collections::BTreeSet;

use crate::tokenizer::Analyzer;

/// Markers placed around highlighted words.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Highlight<'a> {
    pub open: &'a str,
    pub close: &'a str,
}

impl Default for Highlight<'_> {
    fn default() -> Self {
        Self {
            open: "[",
            close: "]",
        }
    }
}

/// Builds a snippet of about `window` indexed words from `text`, choosing the
/// window that contains the most query terms (a sliding-window maximum).
pub fn snippet(
    analyzer: &Analyzer,
    text: &str,
    terms: &BTreeSet<&str>,
    window: usize,
    highlight: Highlight<'_>,
) -> String {
    let tokens = analyzer.analyze(text);
    if tokens.is_empty() || window == 0 {
        return String::new();
    }
    let is_hit: Vec<bool> = tokens
        .iter()
        .map(|t| terms.contains(t.term.as_str()))
        .collect();
    let window = window.min(tokens.len());

    // Slide a fixed-size window, tracking the count of hits inside it.
    let mut hits: usize = is_hit[..window].iter().filter(|&&h| h).count();
    let (mut best_start, mut best_hits) = (0, hits);
    for start in 1..=tokens.len() - window {
        hits = hits + usize::from(is_hit[start + window - 1]) - usize::from(is_hit[start - 1]);
        if hits > best_hits {
            best_start = start;
            best_hits = hits;
        }
    }
    let end = best_start + window;

    let mut out = String::new();
    if best_start > 0 {
        out.push_str("… ");
    }
    for i in best_start..end {
        if i > best_start {
            out.push_str(&collapse_whitespace(
                &text[tokens[i - 1].end..tokens[i].start],
            ));
        }
        let word = &text[tokens[i].start..tokens[i].end];
        if is_hit[i] {
            out.push_str(highlight.open);
            out.push_str(word);
            out.push_str(highlight.close);
        } else {
            out.push_str(word);
        }
    }
    if end < tokens.len() {
        out.push_str(" …");
    }
    out
}

fn collapse_whitespace(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    let mut in_space = false;
    for c in s.chars() {
        if c.is_whitespace() {
            if !in_space {
                out.push(' ');
            }
            in_space = true;
        } else {
            out.push(c);
            in_space = false;
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn picks_densest_window_and_highlights() {
        let text =
            "Intro words here. Later the BM25 ranking\nfunction scores ranked results. Outro.";
        let terms: BTreeSet<&str> = ["rank", "bm25"].into_iter().collect();
        let s = snippet(&Analyzer::english(), text, &terms, 5, Highlight::default());
        assert_eq!(s, "… [BM25] [ranking] function scores [ranked] …");
    }

    #[test]
    fn short_text_has_no_ellipses() {
        let terms: BTreeSet<&str> = ["rust"].into_iter().collect();
        let s = snippet(
            &Analyzer::english(),
            "Rust rocks",
            &terms,
            10,
            Highlight::default(),
        );
        assert_eq!(s, "[Rust] rocks");
    }

    #[test]
    fn empty_text_gives_empty_snippet() {
        let terms = BTreeSet::new();
        assert_eq!(
            snippet(&Analyzer::english(), "", &terms, 10, Highlight::default()),
            ""
        );
    }
}
