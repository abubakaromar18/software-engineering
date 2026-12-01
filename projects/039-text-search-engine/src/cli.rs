//! Command-line front end. Parsing and execution are separate, and output
//! goes to injected writers, so the whole CLI is unit-testable.

use std::fmt;
use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};

use crate::error::Result;
use crate::index::InvertedIndex;
use crate::persist;
use crate::query::Query;
use crate::scoring::{Bm25, Scorer, TfIdf};
use crate::search::Searcher;
use crate::snippet::{snippet, Highlight};
use crate::tokenizer::Analyzer;

pub const USAGE: &str = "\
Usage:
  tsearch index <DIR> [--out FILE] [--no-stem]
      Index every .txt and .md file under DIR (default output: index.tsix)
  tsearch query <INDEX> <QUERY> [--limit N] [--scorer bm25|tfidf] [--k1 X] [--b X]
      Search a saved index. Query syntax: word  +required  -excluded  \"a phrase\"
  tsearch stats <INDEX>
      Show vocabulary and document statistics
  tsearch help";

const SNIPPET_WORDS: usize = 12;
const TOP_TERMS: usize = 10;

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum ScorerChoice {
    Bm25 { k1: f64, b: f64 },
    TfIdf,
}

#[derive(Debug, Clone, PartialEq)]
pub enum Command {
    Index {
        dir: PathBuf,
        out: PathBuf,
        stemming: bool,
    },
    Query {
        index: PathBuf,
        query: String,
        limit: usize,
        scorer: ScorerChoice,
    },
    Stats {
        index: PathBuf,
    },
    Help,
}

/// A command-line mistake (as opposed to a runtime failure).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UsageError(pub String);

impl fmt::Display for UsageError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for UsageError {}

fn usage<T>(message: impl Into<String>) -> std::result::Result<T, UsageError> {
    Err(UsageError(message.into()))
}

/// Parses arguments (without the program name).
pub fn parse_args<I>(args: I) -> std::result::Result<Command, UsageError>
where
    I: IntoIterator<Item = String>,
{
    let mut args = args.into_iter();
    let Some(sub) = args.next() else {
        return usage("missing command");
    };
    let mut positional = Vec::new();
    let mut flags: Vec<(String, Option<String>)> = Vec::new();
    while let Some(arg) = args.next() {
        if arg == "--no-stem" {
            flags.push((arg, None));
        } else if arg.starts_with("--") {
            let Some(value) = args.next() else {
                return usage(format!("{arg} needs a value"));
            };
            flags.push((arg, Some(value)));
        } else {
            positional.push(arg);
        }
    }

    let take_flag =
        |flags: &mut Vec<(String, Option<String>)>, name: &str| -> Option<Option<String>> {
            let i = flags.iter().position(|(f, _)| f == name)?;
            Some(flags.remove(i).1)
        };
    let parse_num = |name: &str, value: Option<String>| -> std::result::Result<f64, UsageError> {
        let value = value.unwrap_or_default();
        value
            .parse::<f64>()
            .map_err(|_| UsageError(format!("{name} expects a number, got '{value}'")))
    };

    let command = match (sub.as_str(), positional.as_slice()) {
        ("help" | "--help" | "-h", []) => Command::Help,
        ("index", [dir]) => Command::Index {
            dir: PathBuf::from(dir),
            out: take_flag(&mut flags, "--out")
                .flatten()
                .map_or_else(|| "index.tsix".into(), PathBuf::from),
            stemming: take_flag(&mut flags, "--no-stem").is_none(),
        },
        ("query", [index, query]) => {
            let limit = match take_flag(&mut flags, "--limit").flatten() {
                None => 10,
                Some(v) => match v.parse::<usize>() {
                    Ok(n) if n > 0 => n,
                    _ => return usage(format!("--limit expects a positive integer, got '{v}'")),
                },
            };
            let defaults = Bm25::default();
            let k1 = match take_flag(&mut flags, "--k1") {
                Some(v) => parse_num("--k1", v)?,
                None => defaults.k1(),
            };
            let b = match take_flag(&mut flags, "--b") {
                Some(v) => parse_num("--b", v)?,
                None => defaults.b(),
            };
            let scorer = match take_flag(&mut flags, "--scorer").flatten().as_deref() {
                None | Some("bm25") => ScorerChoice::Bm25 { k1, b },
                Some("tfidf" | "tf-idf") => ScorerChoice::TfIdf,
                Some(other) => {
                    return usage(format!("unknown scorer '{other}' (expected bm25 or tfidf)"))
                }
            };
            Command::Query {
                index: index.into(),
                query: query.clone(),
                limit,
                scorer,
            }
        }
        ("stats", [index]) => Command::Stats {
            index: index.into(),
        },
        ("index" | "query" | "stats" | "help", _) => {
            return usage(format!("wrong number of arguments for '{sub}'"))
        }
        _ => return usage(format!("unknown command '{sub}'")),
    };
    if let Some((flag, _)) = flags.first() {
        return usage(format!("unexpected option '{flag}' for '{sub}'"));
    }
    Ok(command)
}

/// Executes a command, writing results to `out` and warnings to `err`.
pub fn run(command: Command, out: &mut dyn Write, err: &mut dyn Write) -> Result<()> {
    match command {
        Command::Help => writeln!(out, "{USAGE}")?,
        Command::Index {
            dir,
            out: path,
            stemming,
        } => {
            let analyzer = if stemming {
                Analyzer::english()
            } else {
                Analyzer::new(english_stopwords(), false)
            };
            let index = index_directory(&dir, analyzer, err)?;
            persist::save(&index, &path)?;
            writeln!(
                out,
                "Indexed {} documents ({} distinct terms) into {}",
                index.len(),
                index.term_count(),
                path.display()
            )?;
        }
        Command::Query {
            index,
            query,
            limit,
            scorer,
        } => {
            let index = persist::load(&index)?;
            let query = Query::parse(&query, index.analyzer())?;
            let scorer: Box<dyn Scorer> = match scorer {
                ScorerChoice::Bm25 { k1, b } => Box::new(Bm25::new(k1, b)?),
                ScorerChoice::TfIdf => Box::new(TfIdf),
            };
            let hits = Searcher::new(&index, scorer.as_ref()).search(&query, limit);
            if hits.is_empty() {
                writeln!(out, "No matches.")?;
            }
            let terms = query.positive_terms();
            for (rank, hit) in hits.iter().enumerate() {
                writeln!(out, "{:>2}. {:>7.4}  {}", rank + 1, hit.score, hit.name)?;
                if let Some(doc) = index.document(hit.doc) {
                    let text = snippet(
                        index.analyzer(),
                        &doc.body,
                        &terms,
                        SNIPPET_WORDS,
                        Highlight::default(),
                    );
                    writeln!(out, "             {text}")?;
                }
            }
        }
        Command::Stats { index } => {
            let index = persist::load(&index)?;
            writeln!(out, "documents:        {}", index.len())?;
            writeln!(out, "distinct terms:   {}", index.term_count())?;
            writeln!(
                out,
                "avg doc length:   {:.1} terms",
                index.average_document_length()
            )?;
            writeln!(
                out,
                "stemming:         {}",
                if index.analyzer().stemming() {
                    "on"
                } else {
                    "off"
                }
            )?;
            let mut by_df: Vec<(&str, usize)> = index.terms().map(|(t, p)| (t, p.len())).collect();
            by_df.sort_unstable_by(|a, b| b.1.cmp(&a.1).then(a.0.cmp(b.0)));
            writeln!(out, "most common terms (document frequency):")?;
            for (term, df) in by_df.into_iter().take(TOP_TERMS) {
                writeln!(out, "  {term:<16} {df}")?;
            }
        }
    }
    Ok(())
}

fn english_stopwords() -> Vec<String> {
    Analyzer::english()
        .stopwords_sorted()
        .into_iter()
        .map(String::from)
        .collect()
}

/// Indexes every `.txt`/`.md` file under `dir`, in sorted path order so
/// document ids (and therefore tie-breaks) are reproducible.
pub fn index_directory(
    dir: &Path,
    analyzer: Analyzer,
    err: &mut dyn Write,
) -> Result<InvertedIndex> {
    let mut files = Vec::new();
    collect_files(dir, &mut files)?;
    files.sort();
    let mut index = InvertedIndex::new(analyzer);
    for path in files {
        let name = path
            .strip_prefix(dir)
            .unwrap_or(&path)
            .components()
            .map(|c| c.as_os_str().to_string_lossy())
            .collect::<Vec<_>>()
            .join("/");
        match fs::read_to_string(&path) {
            Ok(body) => {
                index.add_document(name, body)?;
            }
            Err(e) => writeln!(err, "warning: skipping {}: {e}", path.display())?,
        }
    }
    Ok(index)
}

fn collect_files(dir: &Path, files: &mut Vec<PathBuf>) -> Result<()> {
    for entry in fs::read_dir(dir)? {
        let path = entry?.path();
        if path.is_dir() {
            collect_files(&path, files)?;
        } else if matches!(
            path.extension().and_then(|e| e.to_str()),
            Some("txt" | "md")
        ) {
            files.push(path);
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn args(s: &str) -> Vec<String> {
        s.split_whitespace().map(String::from).collect()
    }

    #[test]
    fn parses_query_with_options() {
        let cmd = parse_args(args(
            "query idx.tsix rust --limit 3 --scorer bm25 --k1 2 --b 0.5",
        ))
        .unwrap();
        assert_eq!(
            cmd,
            Command::Query {
                index: "idx.tsix".into(),
                query: "rust".into(),
                limit: 3,
                scorer: ScorerChoice::Bm25 { k1: 2.0, b: 0.5 },
            }
        );
    }

    #[test]
    fn parses_index_defaults() {
        assert_eq!(
            parse_args(args("index data --no-stem")).unwrap(),
            Command::Index {
                dir: "data".into(),
                out: "index.tsix".into(),
                stemming: false
            }
        );
    }

    #[test]
    fn reports_usage_errors() {
        for bad in [
            "",
            "frobnicate x",
            "query only-index",
            "query i q --limit 0",
            "query i q --scorer pagerank",
            "stats i --limit 3",
            "index d --out",
            "query i q --k1 abc",
        ] {
            assert!(parse_args(args(bad)).is_err(), "{bad:?} should be rejected");
        }
    }
}
