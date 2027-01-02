# 071 · Raft Consensus

**Stack:** Go (standard library only) · **Level:** Advanced · **Area:** Distributed systems

An implementation of the Raft consensus algorithm covering leader election and
log replication, plus the Pre-Vote and CheckQuorum extensions from Diego
Ongaro's thesis. It runs on a **deterministic simulated network** that delays,
reorders, drops and duplicates messages, partitions the cluster, and crashes
and restarts nodes. A safety checker verifies Raft's guarantees after every
simulated tick.

A replicated key-value store sits on top, so each test and demo ends by
checking that every replica holds the same data.

```console
$ go run ./cmd/raftsim -scenario=partition
t=  20  node 3 is leader for term 1
t=  20  client: put color=blue via node 3 -> log index 2
t=  40  PARTITION  [3 1] | [2 4 5]
t=  40  client: put color=red via node 3 -> log index 3
t=  40  (node 3 cannot reach a majority, so that write can never commit)
t=  90  node 5 is leader for term 4
t=  90  client: put color=green via node 5 -> log index 4
t=  90  node 3 stepped down (CheckQuorum)
t=  90  HEAL
t=  96  converged: every node applied the same log

node   role       term applied  state
1      follower      4       4  {color=green}
2      follower      4       4  {color=green}
3      follower      4       4  {color=green}
4      follower      4       4  {color=green}
5      leader        4       4  {color=green}

messages: 514 sent, 368 delivered, 10 dropped, 113 blocked by partitions
safety checks passed on every tick; all replicas identical
```

The write `color=red` went to a leader that could no longer reach a majority.
The leader accepted it but never committed it. After the partition healed, the
new leader's log overwrote it on every node.

## What's implemented

| Feature | Where |
|---|---|
| Leader election with randomized timeouts (§5.2) | `raft/node.go`: `tickElection`, `campaign`, `poll` |
| Election restriction: vote only for up-to-date logs (§5.4.1) | `raftLog.isUpToDate` |
| Log replication, consistency check, conflict truncation (§5.3) | `sendAppend`, `raftLog.maybeAppend` |
| Fast log backtracking: skip a whole term per round trip | `raftLog.conflictHint`, `nextAfterReject` |
| Commit only current-term entries by counting replicas (§5.4.2, Figure 8) | `maybeCommit`, plus a no-op entry on election |
| Persist before send: HardState + entries reach storage before any message goes out | the `Ready` / `Advance` contract |
| Crash recovery from persisted term, vote, log and commit index | `NewNode`, `MemoryStorage` |
| Pre-Vote (thesis §9.6): a rejoining node can't inflate the term | `PreCandidate` role |
| CheckQuorum and leader stickiness: an isolated leader steps down | `tickLeader`, `inLease` |
| Batching: at most `MaxEntriesPerMsg` entries per AppendEntries | `Config.MaxEntriesPerMsg` |

Not implemented: membership changes, log compaction and snapshots, and
linearizable reads. See [Extensions](#possible-extensions).

## Architecture

```mermaid
flowchart LR
    subgraph app["Application loop (sim.Cluster)"]
        direction TB
        T[Tick] --> N
        S[Step msg] --> N
        P[Propose] --> N
        N["raft.Node<br/>(pure state machine)"] -->|Ready| R{{"1 persist HardState + entries<br/>2 send messages<br/>3 apply committed entries<br/>4 Advance"}}
    end
    R -->|Save| ST[(MemoryStorage<br/>survives crashes)]
    R -->|Send| NET[["sim.Network<br/>delay · reorder · drop<br/>duplicate · partition"]]
    NET -->|Due| S
    R -->|Apply| KV[kv.Store]
    CH[Checker] -. after every tick .-> ST
    CH -. observes .-> N
```

```
raft/   protocol core: Node, raftLog, Config, Storage   (no I/O, no goroutines, no clock)
sim/    Network (min-heap of in-flight messages), Cluster harness, safety Checker
kv/     the replicated state machine: put/delete commands encoded as JSON
cmd/raftsim/  narrated demo scenarios
```

### Role transitions

```mermaid
stateDiagram-v2
    [*] --> Follower
    Follower --> PreCandidate: election timeout (PreVote on)
    Follower --> Candidate: election timeout (PreVote off)
    PreCandidate --> Candidate: majority of pre-votes
    PreCandidate --> Follower: rejected / sees leader
    Candidate --> Leader: majority of votes
    Candidate --> Candidate: split vote, timeout
    Candidate --> Follower: AppendEntries from current leader / higher term
    Leader --> Follower: higher term / lost quorum (CheckQuorum)
```

## Design decisions and trade-offs

**The protocol is a deterministic state machine with no I/O.** `raft.Node` never
sleeps, spawns goroutines, reads a clock or opens a socket. Time is `Tick()`,
input is `Step()`, and output is `Ready()`. This is the design etcd/raft uses.
The node can then be driven by a real network and disk in production, or by a
simulator in tests, with no change to its code. The cost is that the caller
has to follow the `Ready` contract (persist, send, apply, `Advance`). The
package documents that order and the simulator shows it.

**Deterministic simulation instead of real goroutines and timers.** One seeded
RNG drives every random choice: network delay, drops, election timeouts and
fault injection. A failing seed replays the same interleaving every time, and
`TestSimulationIsDeterministic` checks that. Tests built on `time.Sleep` tend
to be flaky and to explore few interleavings. The simulator covers thousands
of schedules in seconds. The trade-off is that it can't find bugs in a real
transport layer, because there isn't one.

**Safety is checked as properties, not as examples.** After each tick, the
`Checker` asserts the Figure 3 guarantees against what nodes *persisted and
applied*:

- Election Safety: at most one leader per term.
- Log Matching: if two logs agree on an entry's index and term, they agree on everything before it.
- Leader Completeness: a leader holds every entry committed before its term.
- State Machine Safety: no two nodes apply different entries at the same index.
- Terms never go backwards, and entries are applied in order.

The checker found one of its own bugs during development. An entry from term
13 can be committed during term 23, via that leader's no-op, so a stale leader
of term 22 is allowed to lack it. The check now bounds the *commit* term
rather than the entry term, which is a subtle point of the paper.

**Heartbeats are empty AppendEntries, and every heartbeat retransmits.** The
leader sends each follower everything from its `next` index on every
heartbeat. Lost messages are repaired without per-message retry timers. A
slow follower may get duplicate entries, which `maybeAppend` tolerates because
matching entries are skipped rather than rewritten. There is no optimistic
pipelining, which keeps `next` simple to reason about but costs throughput on
high-latency links.

**Stale responses are recognized structurally.** A rejection counts only if it
answers the append the leader would send now (`m.Index == next-1`). Anything
else is left over from an earlier attempt and is ignored. Successful
responses only ever move `match` and `next` forward.

**Panics are reserved for broken invariants.** Overwriting a committed entry
or committing past the end of the log means the implementation itself is
wrong. Continuing would silently corrupt replicas, so those cases panic.
Invalid configuration and corrupt persisted state return errors from
`NewNode`.

**Pre-Vote and CheckQuorum are optional, and the tests show why they exist.**
`TestPreVotePreventsDisruption` runs the same scenario with each setting. With
Pre-Vote off, a follower that was isolated for a long time comes back with an
inflated term and deposes a healthy leader. With Pre-Vote on, the term doesn't
move. `TestPartitionedLeaderWithoutCheckQuorum` shows an isolated leader
believing it leads indefinitely without CheckQuorum. `TestAsymmetricPartition`
covers a leader that can send but not receive. Followers keep getting
heartbeats, so only CheckQuorum makes the leader step aside.

## Build, run, test

Requires Go 1.24+. No third-party dependencies.

```sh
make test      # go test ./...   (unit tests + 60 randomized chaos schedules)
make race      # the same under the race detector
make chaos     # 400 chaos schedules (200 seeds × PreVote on/off)
make demo      # the partition scenario above
go run ./cmd/raftsim -scenario=chaos -seed=3 -ticks=1000
go run ./cmd/raftsim -scenario=partition -nodes=3 -v   # with protocol-level logging
```

`raftsim` flags: `-scenario`, `-nodes`, `-seed`, `-ticks`, `-drop`,
`-prevote`, `-checkquorum`, `-v`.

### What the tests cover

- **`raft/log_test.go`**: rejection of corrupt persisted state, the up-to-date rule, every `maybeAppend` case (mismatch, duplicate, conflict truncation, commit clamping), the refusal to overwrite committed entries, conflict hints, and slices that don't alias the log.
- **`raft/node_test.go`**: config validation, single-node clusters, vote-granting rules, the Figure 8 commit rule, stepping down on a higher term, fast backtracking and ignoring stale rejections, Pre-Vote term behavior, CheckQuorum step-down and lease, and restart from storage.
- **`sim/cluster_test.go`**: stable leadership, replication, leader in a minority partition (uncommitted writes are discarded), leader crash, restart of the whole cluster, a follower 300 entries behind, Pre-Vote on and off, asymmetric partitions, detection of deliberately broken histories by the checker, and determinism.
- **`sim/chaos_test.go`**: 5-node clusters under random partitions, crashes, leader crashes and restarts, with 5% message loss, 2% duplication and reordering, all while a client writes. Safety is checked on every tick. At the end, liveness: after healing, the cluster converges and a final write reaches every replica.

Coverage: raft 89%, sim 88%, kv 97%, cmd 83%.

## Possible extensions

- **Snapshots and log compaction** (§7): `InstallSnapshot` for followers that fall behind the compacted prefix.
- **Membership changes** (§6): single-server changes or joint consensus.
- **Linearizable reads** via ReadIndex or leader leases, instead of sending reads through the log.
- **Leadership transfer** (thesis §3.10) using TimeoutNow.
- **A real transport**: drive `Node` from a goroutine with gRPC or TCP and a file-backed `Storage` with fsync, so the same core runs across processes.
- **Pipelining and flow control**: optimistic `next` updates with an in-flight window.
- **Linearizability checking** of client histories with a Porcupine-style checker.
