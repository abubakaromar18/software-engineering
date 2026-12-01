//! End-to-end behaviour of indexing, querying, ranking and persistence.

use text_search_engine::{persist, Bm25, InvertedIndex, Query, Scorer, Searcher, TfIdf};

fn corpus() -> InvertedIndex {
    let mut index = InvertedIndex::default();
    for (name, body) in [
        ("short-rust", "Rust is a systems language. Rust is fast."),
        (
            "long-rust",
            "Rust appears here once, followed by a great many words about \
                       compilers, memory, ownership, borrowing, lifetimes, traits, \
                       generics, macros, modules, crates, cargo, testing and tooling. \
                       Rust again, and rust once more for good measure.",
        ),
        (
            "python",
            "Python is a friendly language for scripting and data science.",
        ),
        (
            "phrase",
            "The inverted index is the heart of a search engine.",
        ),
        (
            "scrambled",
            "An index that is inverted: the engine search heart.",
        ),
    ] {
        index.add_document(name, body).unwrap();
    }
    index
}

fn names(index: &InvertedIndex, query: &str, scorer: &dyn Scorer) -> Vec<String> {
    let query = Query::parse(query, index.analyzer()).unwrap();
    Searcher::new(index, scorer)
        .search(&query, 10)
        .into_iter()
        .map(|h| h.name)
        .collect()
}

#[test]
fn bm25_prefers_short_focused_documents_and_tfidf_does_not() {
    let index = corpus();
    // long-rust has more occurrences (4 vs 2) but is far longer.
    assert_eq!(
        names(&index, "rust", &Bm25::default()),
        ["short-rust", "long-rust"]
    );
    assert_eq!(names(&index, "rust", &TfIdf), ["long-rust", "short-rust"]);
}

#[test]
fn optional_terms_union_and_rank_by_coverage() {
    let index = corpus();
    let hits = names(&index, "language python", &Bm25::default());
    assert_eq!(hits[0], "python"); // matches both terms
    assert!(hits.contains(&"short-rust".to_string()));
    assert_eq!(hits.len(), 2);
}

#[test]
fn required_and_excluded_terms_filter_results() {
    let index = corpus();
    assert_eq!(
        names(&index, "+language -python", &Bm25::default()),
        ["short-rust"]
    );
    assert_eq!(
        names(&index, "+language +scripting", &Bm25::default()),
        ["python"]
    );
    assert!(names(&index, "+rust +python", &Bm25::default()).is_empty());
}

#[test]
fn phrases_require_adjacency_and_order() {
    let index = corpus();
    assert_eq!(
        names(&index, "\"inverted index\"", &Bm25::default()),
        ["phrase"]
    );
    assert_eq!(
        names(&index, "\"search engine\"", &Bm25::default()),
        ["phrase"]
    );
    // Both documents contain the words, only one in this order.
    assert_eq!(names(&index, "+index +inverted", &Bm25::default()).len(), 2);
    assert!(names(&index, "\"engine search heart\"", &Bm25::default()) == ["scrambled"]);
    // Excluding a phrase leaves the scrambled document.
    assert_eq!(
        names(&index, "+inverted -\"inverted index\"", &Bm25::default()),
        ["scrambled"]
    );
}

#[test]
fn query_terms_are_stemmed_like_documents() {
    let index = corpus();
    assert_eq!(
        names(&index, "languages", &Bm25::default()),
        names(&index, "language", &Bm25::default())
    );
    assert_eq!(names(&index, "INDEXES", &Bm25::default()).len(), 2);
}

#[test]
fn limit_returns_best_hits_in_score_order() {
    let index = corpus();
    let query = Query::parse("rust language python index", index.analyzer()).unwrap();
    let bm25 = Bm25::default();
    let searcher = Searcher::new(&index, &bm25);
    let all = searcher.search(&query, 100);
    let top2 = searcher.search(&query, 2);
    assert_eq!(top2, all[..2]);
    assert!(all.windows(2).all(|w| w[0].score >= w[1].score));
    assert!(searcher.search(&query, 0).is_empty());
}

#[test]
fn removed_documents_disappear_from_results() {
    let mut index = corpus();
    index.remove_document("python").unwrap();
    assert!(names(&index, "python", &Bm25::default()).is_empty());
    assert_eq!(names(&index, "language", &Bm25::default()), ["short-rust"]);
}

#[test]
fn persisted_index_gives_identical_results() {
    let index = corpus();
    let path = std::env::temp_dir().join(format!("tsearch-test-{}.tsix", std::process::id()));
    persist::save(&index, &path).unwrap();
    let loaded = persist::load(&path).unwrap();
    std::fs::remove_file(&path).unwrap();
    for q in ["rust", "+language -python", "\"inverted index\" engine"] {
        let a = Query::parse(q, index.analyzer()).unwrap();
        let b = Query::parse(q, loaded.analyzer()).unwrap();
        assert_eq!(
            Searcher::new(&index, &Bm25::default()).search(&a, 10),
            Searcher::new(&loaded, &Bm25::default()).search(&b, 10),
        );
    }
}

#[test]
fn larger_generated_corpus_matches_brute_force() {
    // Deterministic pseudo-random documents over a small vocabulary.
    let vocab = [
        "alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel",
    ];
    let mut seed = 7u64;
    let mut next = move || {
        seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1);
        (seed >> 33) as usize
    };
    let mut index = InvertedIndex::default();
    let mut bodies = Vec::new();
    for i in 0..300 {
        let len = 5 + next() % 30;
        let words: Vec<&str> = (0..len).map(|_| vocab[next() % vocab.len()]).collect();
        let body = words.join(" ");
        index.add_document(format!("doc{i}"), body.clone()).unwrap();
        bodies.push(words);
    }
    let query = Query::parse("+alpha +\"bravo charlie\" -golf", index.analyzer()).unwrap();
    let mut got: Vec<String> = Searcher::new(&index, &Bm25::default())
        .search(&query, usize::MAX)
        .into_iter()
        .map(|h| h.name)
        .collect();
    got.sort();
    let mut expected: Vec<String> = bodies
        .iter()
        .enumerate()
        .filter(|(_, w)| {
            w.contains(&"alpha")
                && !w.contains(&"golf")
                && w.windows(2).any(|p| p == ["bravo", "charlie"])
        })
        .map(|(i, _)| format!("doc{i}"))
        .collect();
    expected.sort();
    assert!(!expected.is_empty());
    assert_eq!(got, expected);
}
