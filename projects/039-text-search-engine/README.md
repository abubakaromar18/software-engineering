# Text Search Engine (Rust)

A full-text search engine built from scratch in Rust with no runtime
dependencies. It tokenizes and stems text, builds a **positional inverted
index**, and answers queries with **BM25** or **TF-IDF** ranking. Queries can
use **required**, **excluded** and **optional** terms and **"phrase queries"**.
Indexes are saved in a compact, versioned, checksummed binary format, and the
`tsearch` CLI highlights query terms in result snippets.

```text
$ tsearch index data --out demo.tsix
Indexed 8 documents (188 distinct terms) into demo.tsix

$ tsearch query demo.tsix 'ranking +"term frequency"' --limit 3
 1.  2.8624  bm25-ranking.txt
             … extends TF-IDF with two ideas. [Term] [frequency] saturates, so the tenth occurrence of a [term] …
 2.  2.6472  tf-idf.txt
             TF-IDF [Term] [frequency] times inverse document [frequency] weights a [term] by how often …

$ tsearch query demo.tsix 'index -inverted' --limit 3
 1.  0.8870  tokenization.txt
             … A stemmer then strips suffixes so that "[indexing]", "[indexed]" and "[indexes] …
 2.  0.4794  compression.txt
             … writes small gaps in a single byte. Compressed postings make the [index] …
```

## Query language

| Syntax          | Meaning                                                       |
|-----------------|---------------------------------------------------------------|
| `word`          | optional: matching more optional clauses ranks a result higher |
| `+word`         | required: every result must contain it                        |
| `-word`         | excluded: no result may contain it                            |
| `"two words"`   | phrase: the words must be adjacent and in order (works with `+`/`-`) |
| `e-mail`        | a word that splits into several tokens is treated as a phrase  |

If any clause is required, the results are the documents that match **all**
required clauses. Otherwise they are the documents that match **any**
optional clause. Excluded clauses are then removed. Every non-excluded clause
that a document matches adds to its score. Query text goes through the same
analyzer as documents, so `INDEXES`, `indexed` and `indexing` all match
`index`.

## Architecture

```mermaid
flowchart LR
    T[Text] --> A[Analyzer<br/>split · lowercase · stopwords · stem]
    A -->|tokens + positions| I[(InvertedIndex<br/>term → postings)]
    Q[Query string] --> P[Query parser] -->|uses same Analyzer| C[Clauses]
    C --> S[Searcher]
    I --> S
    S -->|candidates: ∩ required, ∪ optional, − excluded| M[Phrase matching]
    M --> R[Scorer trait<br/>BM25 / TF-IDF] --> K[Top-k heap] --> H[Hits + snippets]
    I <-->|encode / decode| F[(.tsix file)]
```

| Module        | Responsibility                                                        |
|---------------|-----------------------------------------------------------------------|
| `tokenizer`   | Word splitting with byte spans, stopwords, a light English stemmer    |
| `index`       | Positional inverted index: add/remove documents, invariant checks     |
| `set_ops`     | Sorted-list intersect (merge or **galloping**), union, difference     |
| `query`       | Hand-written parser for the query language, errors with byte offsets  |
| `scoring`     | `Scorer` trait with `Bm25` and `TfIdf` strategies                     |
| `search`      | Candidate selection, phrase matching, merge-join scoring, top-k       |
| `snippet`     | Sliding-window "densest region" snippets with highlights              |
| `persist`     | Binary format: varints, delta encoding, FNV-1a checksum, atomic save  |
| `cli`         | Argument parsing and commands, writing to injected `Write` handles    |

## Engineering concepts and design decisions

- **Positional postings.** Each posting stores the term's word positions, so
  the same index serves both bag-of-words ranking and exact phrase matching.
  The cost is a larger index than a frequency-only one.
- **Stopwords keep their positions.** The analyzer drops `of` but still
  counts it. So the query `"university of chicago"` becomes `university@0
  chicago@2` and matches the text correctly, without storing stopwords.
- **One analyzer for index and query, stored with the index.** If they
  differed, terms would silently fail to match. The analyzer's settings are
  saved in the index file, so `tsearch query` always uses the analyzer that
  built the index.
- **Light stemmer instead of Porter.** It handles plurals and `-ing`/`-ed`,
  which covers most of the recall gain, in about 40 lines. Its stems are not
  always real words (`quoted` → `quot`). That doesn't matter, because
  documents and queries are stemmed the same way.
- **Strategy pattern for scoring.** `Searcher` takes `&dyn Scorer`. BM25 uses
  Lucene's IDF, which is never negative, and checks that `k1 ≥ 0` and
  `0 ≤ b ≤ 1`. TF-IDF is kept as a baseline. The tests show the difference:
  TF-IDF ranks a long document with many mentions first, while BM25 ranks a
  short, focused document first.
- **Algorithms on sorted lists.** Document ids are assigned in increasing
  order, so appending keeps every posting list sorted for free. Required
  clauses are intersected shortest-first. Intersection switches to
  **galloping search** (O(n log(m/n))) when one list is 8× longer than the
  other. Scores are added up with a linear merge-join instead of a hash map,
  and the top *k* results are kept in an O(n log k) bounded heap. Equal
  scores are ordered by document id, so results are deterministic.
- **Persistence you can trust.** The file has a magic number, a format
  version and an FNV-1a checksum. Numbers are LEB128 varints, and ids and
  positions are delta-encoded. Loading re-checks every structural invariant
  (sorted postings, no dangling document ids, increasing positions). A count
  is rejected if it is larger than the bytes left in the file, so a bad file
  can't trigger a huge memory allocation. Saves write a temporary file and
  then rename it, so a crash can't leave a half-written index. Terms are
  written in sorted order, so the same index always produces the same bytes.
- **Errors.** There is one `Error` enum (`QueryParse` with a byte offset,
  `CorruptIndex`, `UnsupportedVersion`, …) and no panics on user input. The
  CLI exits with code 2 for usage mistakes and 1 for runtime failures.
- **Testable CLI.** Parsing returns a `Command` value, and `run` writes to
  `&mut dyn Write`. The binary itself is only about 20 lines.

**Trade-offs and limits:** the whole index lives in memory, and the file is
read in full. Document bodies are stored so snippets and removal work, which
roughly doubles the index size. Removing a document re-analyzes its body
instead of keeping a forward index. Phrase occurrences that overlap are each
counted.

## Build, run and test

Requires Rust 1.74+.

```bash
cargo build --release
cargo run -- index data --out demo.tsix           # index the sample corpus
cargo run -- query demo.tsix '+"posting list" compression'
cargo run -- query demo.tsix 'ranking' --scorer tfidf
cargo run -- query demo.tsix 'ranking' --k1 2.0 --b 0.3
cargo run -- stats demo.tsix
cargo test                                         # unit, integration, CLI and doc tests
```

The test suite has 49 tests:

- **Unit tests** for each module. They cover the stemmer, parser error
  positions, BM25 saturation and length normalization, top-k tie-breaking,
  and varint edge values.
- **Random checks** against reference implementations: set operations are
  compared with `BTreeSet` on 500 random inputs, and a 300-document generated
  corpus is compared with brute-force filtering.
- **Corruption tests** that flip every byte of a saved index and cut it off
  at every length.
- **End-to-end tests** that run the real `tsearch` binary on `data/`.

## Library usage

```rust
use text_search_engine::{Bm25, InvertedIndex, Query, Searcher, persist};

let mut index = InvertedIndex::default();
index.add_document("a", "Inverted indexes power search engines")?;
index.add_document("b", "Search trees keep keys in order")?;

let query = Query::parse("+search \"inverted index\"", index.analyzer())?;
for hit in Searcher::new(&index, &Bm25::default()).search(&query, 10) {
    println!("{:.3} {}", hit.score, hit.name);
}
persist::save(&index, "my.tsix".as_ref())?;
```

## Possible extensions

- Prefix, wildcard and fuzzy (Levenshtein automaton) term matching
- Field-aware indexing (title vs. body) with BM25F weighting
- Segment-based on-disk index with memory-mapped postings and merging
- WAND / block-max WAND to skip low-scoring documents during top-k
- A full Porter or Snowball stemmer behind the `Analyzer` interface
- Concurrent indexing with per-thread segments merged at the end
