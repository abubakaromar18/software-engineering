//! Runs the real `tsearch` binary against the bundled sample corpus.

use std::path::PathBuf;
use std::process::{Command, Output};

fn tsearch(args: &[&str]) -> Output {
    Command::new(env!("CARGO_BIN_EXE_tsearch"))
        .args(args)
        .output()
        .expect("binary runs")
}

fn temp_index(tag: &str) -> PathBuf {
    std::env::temp_dir().join(format!("tsearch-cli-{tag}-{}.tsix", std::process::id()))
}

fn data_dir() -> String {
    format!("{}/data", env!("CARGO_MANIFEST_DIR"))
}

#[test]
fn index_query_and_stats_round_trip() {
    let index = temp_index("main");
    let index_str = index.to_str().unwrap();

    let out = tsearch(&["index", &data_dir(), "--out", index_str]);
    assert!(
        out.status.success(),
        "{}",
        String::from_utf8_lossy(&out.stderr)
    );
    assert!(String::from_utf8_lossy(&out.stdout).starts_with("Indexed 8 documents"));

    let out = tsearch(&[
        "query",
        index_str,
        "\"inverted index\" +phrase",
        "--limit",
        "3",
    ]);
    let stdout = String::from_utf8_lossy(&out.stdout);
    assert!(out.status.success());
    let first = stdout.lines().next().unwrap();
    assert!(first.ends_with("notes/phrase-queries.md"), "{stdout}");
    assert!(stdout.contains("[inverted] [index]"), "{stdout}");

    let out = tsearch(&["query", index_str, "ranking -bm25", "--scorer", "tfidf"]);
    let stdout = String::from_utf8_lossy(&out.stdout);
    assert!(
        stdout.contains("tf-idf.txt") && !stdout.contains("bm25-ranking.txt"),
        "{stdout}"
    );

    let out = tsearch(&["stats", index_str]);
    let stdout = String::from_utf8_lossy(&out.stdout);
    assert!(stdout.contains("documents:        8"), "{stdout}");

    std::fs::remove_file(index).unwrap();
}

#[test]
fn usage_errors_exit_with_code_2() {
    let out = tsearch(&["query"]);
    assert_eq!(out.status.code(), Some(2));
    assert!(String::from_utf8_lossy(&out.stderr).contains("Usage:"));
}

#[test]
fn runtime_errors_exit_with_code_1() {
    let missing = temp_index("missing");
    let out = tsearch(&["stats", missing.to_str().unwrap()]);
    assert_eq!(out.status.code(), Some(1));

    let index = temp_index("badquery");
    let index_str = index.to_str().unwrap();
    assert!(tsearch(&["index", &data_dir(), "--out", index_str])
        .status
        .success());
    let out = tsearch(&["query", index_str, "\"unterminated"]);
    assert_eq!(out.status.code(), Some(1));
    assert!(String::from_utf8_lossy(&out.stderr).contains("unterminated phrase"));
    std::fs::remove_file(index).unwrap();
}
