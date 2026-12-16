# 054 · LSM Key-Value Store

**Stack:** Go (standard library only) · **Level:** Advanced · **Area:** Databases

An embedded, ordered key-value store built on a log-structured merge-tree, the
design behind LevelDB, RocksDB and the storage layer of Cassandra. It has a
write-ahead log with group commit, a lock-free skiplist memtable, immutable
sorted tables with Bloom filters, and background leveled compaction. On top of
those it offers atomic batches, snapshots and consistent iterators.

It is a library plus the `lsmkv` command-line tool:

```console
$ seq -f 'user:%06g' 1 200000 | awk '{print $1"\tname-"NR}' | lsmkv load users.db
loaded 200000 lines
$ lsmkv get users.db user:000042
name-42
$ lsmkv scan -prefix user:00199 -limit 3 users.db
user:001990	name-1990
user:001991	name-1991
user:001992	name-1992
$ lsmkv stats users.db
  level  tables     KiB  entries  tombstones
     L0       2  1390.2    56000           0
     L1       2  3469.9   144000           0
  total       4  4860.1   200000           0
```

## Library usage

```go
db, err := lsm.Open("users.db", lsm.Options{})
defer db.Close()

var batch lsm.Batch
batch.Put([]byte("user:1"), []byte("Ada"))
batch.Put([]byte("user:2"), []byte("Grace"))
err = db.Write(&batch)              // atomic, and durable once it returns

snap, err := db.Snapshot()          // a frozen view
defer snap.Release()
err = db.Delete([]byte("user:1"))
name, err := snap.Get([]byte("user:1")) // still "Ada"

it, err := db.NewIterator(lsm.PrefixRange([]byte("user:")))
defer it.Close()
for it.First(); it.Valid(); it.Next() {
    use(it.Key(), it.Value())
}
err = it.Err()
```

`example_test.go` has a complete version that runs as a test. The library lives in
a module of this repository; it is not published as a package.

## Architecture

```mermaid
flowchart TD
    W[Put / Delete / Write] -->|channel| CL["commitLoop<br/>group commit"]
    CL -->|"1. append, fsync"| WAL[(write-ahead log)]
    CL -->|2. insert| MT["memtable<br/>skiplist"]
    MT -->|full| IM[immutable memtables]
    IM -->|flushLoop| L0["L0: overlapping tables"]
    L0 -->|compactLoop| L1["L1: disjoint tables, 10 MiB"]
    L1 -->|compactLoop| L2["L2: 100 MiB"] --> LN["... L6"]
    FL["flush / compaction"] -.->|version edits| MF[(manifest)]
    R[Get / Iterator] --> MT & IM & L0 & L1 & L2 & LN
```

| Path | Responsibility |
|---|---|
| `db.go`, `write.go` | public API, read path, commit loop, stalls, failure handling |
| `flush.go`, `compaction.go` | the background loops and the choice of what to compact |
| `build.go` | merge output: which versions to keep, where to split tables |
| `version.go`, `manifest.go` | the set of live tables, in memory and on disk |
| `recovery.go` | open, log replay, removal of stray files |
| `iterator.go`, `merge.go` | user-facing iterator over a heap merge of all sources |
| `internal/record` | checksummed log format shared by WAL and manifest |
| `internal/sstable` | table files: prefix-compressed blocks, index, filter, footer |
| `internal/skiplist`, `bloom`, `cache` | the in-memory data structures |
| `internal/vfs` | file-system interface; the real one, and one that simulates power loss |

## Concepts and design decisions

**Multi-version keys.** Every write gets a sequence number, and stored keys are
ordered by `(user key ascending, sequence descending)`. Nothing is updated in
place: an overwrite is a newer version and a delete is a *tombstone*. A read at
sequence *s* takes the first version at or below *s*, which makes snapshots and
atomic batches almost free. A batch becomes visible when one atomic counter moves.

**Group commit.** One goroutine owns the log. Writers that arrive while it waits
for an fsync queue up on a channel, and the next fsync covers all of them. The
trade-off is a goroutine hand-off per write, which shows only when syncing is off.

**Immutable versions instead of locks.** A `version` lists the tables of each
level and is never modified. Readers take a reference and then work without
locks, while compaction installs a new version next to them. Reference counts
delete a replaced table when its last reader is done, so a long-running iterator
costs disk space, not latency. The hazard is that the sequence number and the
version must be captured under the *same* lock: otherwise a compaction in between
could drop the one version the reader needs.

**What compaction may drop.** Live snapshots cut the sequence numbers into
stripes, and only the newest version in each stripe can be seen by anyone. A
tombstone can go only once no deeper level may hold the key; dropping it earlier
would bring the deleted value back.

**Torn write or corruption?** After a crash the log may end in a half-written
record, which should be dropped quietly. A damaged record that had been
acknowledged must be reported. Many stores cannot tell these apart. Here each
record carries a flag saying "everything before me was already fsynced when I was
written". If damage is followed by a flagged record, acknowledged data has rotted
and `Open` returns `ErrCorrupt`; otherwise it is a torn tail. One case remains
ambiguous: damage to the very last record looks the same as a torn write. The
number of bytes dropped is available from `Stats().Recovery`.

**Crash-safe ordering.** A table is fsynced, and its directory entry too, before
the manifest mentions it; the manifest is durable before `CURRENT` is renamed to
point at it; a log is deleted only after the tables replacing it are in the
manifest. Recovery follows the same rules, so a crash *during recovery* is fine.

**Failing once means stopping.** After a failed write or fsync the kernel may have
dropped the dirty pages, so a retry can "succeed" without the data being on disk.
The store therefore turns read-only on the first error and recovers on reopen.

**Backpressure.** If flushing or L0 compaction falls behind, the commit loop waits.
Without that, L0 would grow without bound and every read would get slower.

### Trade-offs

| Choice | Gain | Cost |
|---|---|---|
| LSM-tree rather than a B+ tree ([project 053](../053-b-plus-tree-index/)) | sequential writes, fast random inserts | data is rewritten several times; scans merge many sources |
| Leveled rather than tiered compaction | few tables per read, little wasted space | higher write amplification |
| One compaction at a time | no conflicts between compactions to reason about | does not use several disks or cores |
| All tables kept open, with index and filter in memory | at most one disk read per table probed | a file descriptor per 2 MiB of data |
| JSON manifest records | readable with `strings` while debugging | larger than a binary encoding |
| `NoSync` option | no fsync per write | a power cut loses the latest writes, though never out of order |

### Measurements

From `make bench` on a 2-core cloud VM, with 8-byte random keys and 100-byte values:

| | |
|---|---|
| Durable `Put`, 1 writer | 117 µs |
| Durable `Put`, 64 writers | 7.7 µs (28 writes per fsync) |
| `Put` with `NoSync`, 1 writer | 5.8 µs |
| Load 1 M entries in batches of 100 | 276 k entries/s, write amplification 6.7 |
| `Get`, key present | 1.4 µs (2.3 µs without Bloom filters) |
| `Get`, key absent | 0.23 µs (2.6 µs without) |
| Iterator `Next` | 0.14 µs |

The absent-key case shows what the filters are for: 0.02 tables searched per
lookup instead of 3. Write amplification counts the log, flushes and compactions
up to the end of the load. The `Get` runs had all data in the block cache or page cache.

## Build, run, test

Requires Go 1.24 or later. There are no dependencies and no services to start.

```sh
make build   # bin/lsmkv; run it without arguments for usage
make test
make race    # everything under the race detector
make crash   # only the crash, fault and bit-rot tests, verbose
make fuzz    # 30 s each on the log and block decoders
make bench
make cover   # 92% of statements
```

How it is tested:

- **Crash at every operation.** The in-memory file system tracks what has been
  synced. The test cuts the power at each of about 700 successive file-system
  operations of a workload, keeps a random legal subset of the unsynced state
  (cut-off tails, zeroed holes, lost directory entries), often crashes again
  during recovery, and reopens. The contents must equal the state after exactly
  *n* batches, with *n* no smaller than the number acknowledged.
- **Model test.** Random batches, snapshots, scans, flushes, compactions and
  reopens are compared with a plain Go map, using tiny size limits so that every
  mechanism is triggered.
- **Bit rot.** Flipping bits throughout a closed database must produce an error or
  leave the data intact, with the last log record as the one documented exception.
- **Concurrency.** Writers, scanners and manual compactions run together under
  `-race`; no scan may ever see part of a batch.
- **Fault injection.** One failed write or fsync in each kind of file must stop
  writes, keep reads working, and lose nothing after a reopen.

## Limitations and possible extensions

- Iterators only move forward. Reverse iteration needs a second merge direction.
- Blocks are prefix-compressed but not otherwise compressed.
- The `LOCK` file uses `flock`, so only Unix systems are protected from a second
  process opening the database, and only there are directories fsynced.
- Logs are replayed from memory, which suits the default 4 MiB memtable but not a
  huge one.
- Further ideas: parallel subcompactions, range tombstones, separating large values
  from keys (WiscKey), a table cache with bounded descriptors, optimistic
  transactions on top of sequence numbers.
