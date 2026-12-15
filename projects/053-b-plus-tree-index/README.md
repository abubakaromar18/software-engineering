# 053 · B+ Tree Index

**Stack:** Rust (no runtime dependencies) · **Level:** Advanced · **Area:** Databases

An embedded, ordered key-value index stored in a single file: the data structure
behind nearly every relational database index. It supports insert, delete,
point lookup, and range and prefix scans in both directions. Commits are
**atomic and crash-safe**. It comes as a library and as the `bpt` command-line tool.

```console
$ seq -f 'user:%05g' 1 20000 | awk '{print $1"\tname-"NR}' | bpt load users.db
loaded 20000 lines, 20000 entries in total
$ bpt get users.db user:00042
name-42
$ bpt scan users.db --prefix user:0199 --reverse --limit 3
user:01999	name-1999
user:01998	name-1998
user:01997	name-1997
$ bpt stats users.db
structure       ok
entries         20000
height          2
page size       4096
pages           128 (126 leaf, 1 internal, 0 free, 1 meta)
leaf fill       99.1%
```

## Library usage

```rust
use bptree::{BTree, Options};

let mut tree = BTree::open("users.db", Options::default())?;
tree.insert(b"user:1", b"Ada")?;
tree.insert(b"user:2", b"Grace")?;
tree.commit()?;                       // durable from here on

tree.remove(b"user:1")?;
tree.rollback()?;                     // ... and it is back

for entry in tree.range(b"user:1".as_slice()..)?.rev() {
    let (key, value) = entry?;
}
```

A scan borrows the tree, so modifying the tree during a scan is a compile error,
not a runtime surprise.

## Architecture

```mermaid
flowchart TD
    CLI[main.rs · bpt] --> T
    T["tree.rs<br/>search, insert, delete"] --> P
    S["scan.rs<br/>two-ended iterator"] --> T
    V["verify.rs<br/>invariant checker"] --> P
    P["pager.rs<br/>buffer pool, allocation, transactions"] --> J["journal.rs<br/>redo journal"]
    P --> G["page.rs, meta.rs<br/>byte layout, checksums"]
    P --> ST
    J --> ST{{"Storage trait"}}
    ST --> F[FileStorage]
    ST --> M[MemStorage]
    ST -.tests.-> D[SimDisk]
```

Each layer only knows the one below it. The tree code never sees a file offset,
and the pager never sees a key.

### A page

```text
| header 20 B | slot slot slot →      free space      ← cell | cell | cell |
```

Slots are two-byte offsets kept in key order, and cells fill up from the far end.
Inserting into the middle shifts a few slots rather than whole entries.
Removing leaves a hole that is reclaimed by compaction when the space is needed.

### A commit

1. Write the new image of every changed page to `<index>-journal`; **fsync**.
2. Write the same images into the data file; **fsync**.
3. Truncate the journal.

After a crash during step 1, the journal's checksum does not match, so it is
ignored and the old state is intact. During step 2, the journal is complete, so
opening the index copies the images again. Doing that twice is harmless, which
is why a crash *during recovery* is fine too.

## Design decisions and trade-offs

| Decision | Why | Cost |
|---|---|---|
| Entries may use at most ¼ page | Guarantees any overfull node splits into two halves that both fit and are both ≥ ¼ full | Large values are rejected; they would need overflow pages |
| Minimum fill of ¼, not ½ | With variable-length entries, ½ cannot always be reached | Slightly lower worst-case occupancy |
| One recursive descent returning an `Effect` (`Contained`, `Split`, `Underfull`) | Every change can cause either repair. Rebalancing may install a *longer* separator, so a **delete can split an ancestor**; shrinking a value can trigger a merge | Recursion, bounded by the tree height |
| Shortest separators in internal nodes (`customer:01`, not `customer:0100`) | Higher fan-out, so a shallower tree | Separators are not necessarily existing keys |
| Appending splits leave the left page full | Ascending keys produce ~100 % full leaves instead of ~50 % | The right edge may be sparse, an exception `verify` has to know about |
| Doubly linked leaves | Scans in both directions without revisiting parents | Splits and merges touch one more page |
| *No-steal, force* buffer pool | Uncommitted data never reaches the file, so rollback is "forget the dirty pages" and recovery needs no undo | A transaction's changed pages must fit in memory, and pages are written twice |
| Full-page redo journal | Simple, idempotent, and repairs torn pages for free | More bytes per commit than a logical write-ahead log |
| Page id mixed into the checksum | Detects intact pages at the wrong offset, not just bit rot | None worth mentioning |
| Failed commit blocks the handle | After a failed fsync nobody knows what is on disk; guessing is how databases lose data | The caller must reopen |
| Single writer, advisory file lock | Keeps the focus on the structure | No concurrent access |

## Testing

```bash
cargo test        # everything, about 30 s
make lint         # rustfmt and clippy with warnings as errors
```

- **Model-based property tests** (`tests/model.rs`): random inserts, deletes,
  commits and rollbacks are mirrored in a `BTreeMap`. After *every* operation,
  `verify` checks key order, key ranges, fill, leaf links, uniform depth, and
  that each page is reachable exactly once (no leaks). Keys are chosen to be
  nasty: long shared prefixes and extreme length differences on 512-byte pages.
- **Exhaustive crash tests** (`tests/crash.rs`): a simulated disk fails at each
  write, fsync and truncation of a workload in turn. On restart each unsynced
  write independently survives, vanishes or is torn, and recovery itself may
  crash again. The result must equal a commit boundary, and acknowledged
  commits must never be lost.
- **Scenario tests** (`tests/tree.rs`): reopening with a tiny pool, page reuse,
  corruption reporting, locking, size limits.
- **CLI tests** (`tests/cli.rs`) run the real binary.

The suite was itself checked by injecting faults. Removing either fsync,
skipping a link update on merge, or breaking the delete-causes-split path each
makes at least one test fail.

## Benchmark

`make bench`, 1,048,576 entries (4-byte keys, 16-byte values), commit every
10,000 inserts, on a 2-core cloud VM:

| Operation | Throughput | Note |
|---|---:|---|
| Insert, ascending | 1,390,000/s | leaves 100 % full |
| Insert, random | 55,000/s | leaves 82 % full; each commit rewrites most leaves |
| Get, 4 MiB pool | 200,000/s | about one page read per lookup |
| Get, 64 MiB pool | 570,000/s | 99.7 % pool hits |
| Full scan | 11,400,000/s | follows leaf links |

The gap between ascending and random inserts is the classic argument against
random primary keys, and for log-structured storage in write-heavy workloads.
Reads that miss the pool are served by the OS page cache here, not by a physical
disk. An early version spent most of its time in a byte-at-a-time CRC; switching
to slicing-by-8 doubled random inserts and nearly tripled cold lookups.

## Possible extensions

- Overflow pages for large values
- Bulk loading bottom-up from sorted input, and a `compact` command built on it
- Concurrent readers through copy-on-write roots (as in LMDB) or latch crabbing
- A logical write-ahead log with checkpoints, to avoid writing whole pages twice
- Prefix compression inside leaves
