# 037 · Diff Tool (Myers)

**Stack:** Go 1.22+ (standard library only) · **Level:** Advanced · **Area:** Algorithms

`mdiff` compares two files line by line with Eugene Myers' O(ND) difference
algorithm. It prints a unified diff in the GNU `diff -u` format and can apply a
unified diff back onto a file, the way `patch` does. The engine is generic
over any `comparable` type and implements two variants of the algorithm. Both
always find a **minimal** edit script.

```
$ mdiff testdata/config.old.yaml testdata/config.new.yaml
--- testdata/config.old.yaml
+++ testdata/config.new.yaml
@@ -1,13 +1,14 @@
 service: checkout
-replicas: 2
-image: registry.local/checkout:1.4.0
+replicas: 3
+image: registry.local/checkout:1.5.0
 resources:
   cpu: 250m
   memory: 256Mi
 env:
   LOG_LEVEL: info
-  FEATURE_FLAGS: "cart-v2"
+  FEATURE_FLAGS: "cart-v2,express-pay"
   PAYMENT_TIMEOUT_MS: 3000
 healthcheck:
   path: /healthz
   interval: 10s
+  timeout: 2s
```

That output is byte-for-byte what GNU `diff -u` prints for the same files.

## Features

* **Two Myers variants** chosen with `-algorithm`:
  * `greedy` runs the forward search and keeps a per-round trace for
    backtracking. It takes O((N+M)·D) time and O(D²) memory.
  * `linear` uses the divide-and-conquer "middle snake" refinement. It takes
    the same time and O(N+M) memory.
* **Unified diff output.** Hunk headers follow GNU conventions (`-4,0` for
  an empty range, the `,1` count left out), and `-U n` sets the context.
  Nearby changes merge into one hunk. A file without a final newline gets the
  `\ No newline at end of file` marker.
* **`-w`** ignores all whitespace when comparing lines.
* **`-stat`** prints a one-line summary of the changes.
* **`mdiff apply`** parses a unified diff and applies it. Git-style preambles
  and timestamps are tolerated. Hunks whose context has moved are found by an
  offset search (`-max-offset`), and a hunk that no longer matches is
  reported as a conflict.
* Exit codes follow `diff(1)`: 0 means identical (or the patch applied), 1
  means different (or a hunk conflicted), and 2 means trouble.

## Architecture

```mermaid
flowchart LR
    CLI["cmd/mdiff<br/>flags · I/O · exit codes"] --> U
    subgraph U["internal/unified"]
        L[SplitLines] --> I[intern lines → ints]
        I --> H[buildHunks]
        H --> F[Write / String]
        P[Parse] --> A[Apply + offset search]
    end
    I --> M
    subgraph M["internal/myers  (generic, [T comparable])"]
        D[Diff: trim prefix/suffix] --> G[greedy + backtrack]
        D --> LS[linear: middle snake + recursion]
        G --> C[canonicalize]
        LS --> C
    end
```

The `myers` package knows nothing about files or text. `unified` knows
nothing about how the edit script was found. The CLI only parses flags,
handles I/O and maps outcomes to exit codes. Its logic sits in a
`run(args, stdin, stdout, stderr) int` function, so the tests can drive it
without starting a process.

## How the algorithm works

Picture an edit graph: x moves along the old file and y moves along the new
one. Moving right deletes a line, moving down inserts a line, and a diagonal
move is free wherever `a[x] == b[y]`. A minimal diff is a path from (0,0) to
(N,M) with the fewest non-diagonal moves.

```
        C  B  A  B  A  C          a = ABCABBA
     ┌──┬──┬──┬──┬──┬──┐          b = CBABAC
   A │  │  │ ╲│  │ ╲│  │          D = 5
     ├──┼──┼──┼──┼──┼──┤
   B │  │ ╲│  │ ╲│  │  │     -A -B  C +B  A  B -B  A +C
     ├──┼──┼──┼──┼──┼──┤
   C │ ╲│  │  │  │  │ ╲│
     ...
```

Myers' insight is to search by **distance** rather than by position. Round
*d* records, for each diagonal `k = x − y`, the furthest x that any path with
*d* edits can reach. One edit takes you from diagonal k±1 to k, and then you
follow the free diagonal (a "snake") as far as it goes. The first round that
reaches (N,M) has found the minimal D. Only diagonals −d…d can be reached in
round d, so the total work is O((N+M)·D). That is close to linear for the
usual case where two files are mostly the same.

* **Greedy** (`greedy.go`) saves the slice −d…d of the frontier before each
  round. Backtracking replays the same choice backwards through those
  snapshots to recover the path.
* **Linear space** (`linear.go`) runs the search forwards from (0,0) and
  backwards from (N,M) at the same time, on the reversed sequences. Backward
  diagonal k′ is forward diagonal Δ−k′. The searches overlap after ⌈D/2⌉
  rounds, at a point that lies on an optimal path. The problem is split
  there and each half is solved recursively. Only two frontiers exist at any
  moment.

## Engineering decisions and trade-offs

| Decision | Why | Trade-off |
|---|---|---|
| **The frontier is clamped to the grid** (`frontier.go`). An unreachable diagonal is marked with a sentinel, and a step that would leave the N×M grid is never taken. | The textbook version lets x run past N and relies on a subtle argument to stay correct. Clamping makes every stored point a real point, so forward search, backtracking and overlap checks can all trust it. | There are a few more branches per step. The `step` helper is shared by both variants and by backtracking, so the rule exists in one place. |
| **Lines are interned to ints** before diffing. | The hot loop compares `int`s, not strings. `-w` just changes the interning key, so whitespace-insensitive diffing costs nothing extra. | One map lookup per line up front, plus a map the size of the vocabulary. |
| **Lines keep their `\n`.** | `"x"` and `"x\n"` then compare as different, which is exactly how a missing final newline is detected and marked. | Under `-w` the terminator is ignored as well. GNU `diff -w` behaves the same way. |
| **The common prefix and suffix are trimmed** before searching. | Real diffs are mostly unchanged lines, and this skips them in linear time. | None in practice. The search would find them anyway, just more slowly. |
| **The script is canonicalised.** Inside each block of changes, all deletions come before all insertions. | Output is stable and reads naturally, whichever variant found the path. Both variants produce byte-identical diffs for the golden test. | One extra O(len) pass. |
| **Strict apply with an offset search** and no context "fuzz". | Ignoring context lines is how patches end up applied in the wrong place. An exact match at a nearby offset covers the common case where lines were added above. | A patch whose context really changed is rejected. It is never guessed. |
| **Generic engine** `Diff[T comparable]`. | The same code can diff lines, tokens or bytes. The fuzz test diffs raw bytes. | Only equality is supported, with no similarity scoring. |

From the benchmarks (`make bench`), on 1,000 to 10,000 elements with 2% of
them changed, `greedy` is up to about 2× faster. `linear` gives that speed up
for bounded memory. Its total allocations are higher because each recursion
level allocates fresh frontiers, but its **peak** memory is O(N+M) rather
than O(D²). That matters when D is large, as in diffs of unrelated files.

## Testing strategy

Correctness is checked against independent oracles, not just hand-picked
examples:

* **Known cases**: the worked example from Myers' paper (`ABCABBA` →
  `CBABAC`, D = 5, with its exact script), `kitten`/`sitting`, empty inputs
  and others.
* **Exhaustive check**: every pair of strings over {a, b} up to length 6.
  That is 16,129 pairs per variant, each compared with the O(NM) LCS
  dynamic-programming oracle (`N + M − 2·LCS`).
* **Randomised check**: 2,000 random integer sequences with different alphabet
  sizes, run against the same oracle.
* **Native Go fuzzing** (`FuzzDiff`): checks script validity and minimality
  on arbitrary bytes. It ran about 260k inputs without a failure during
  development. Its seed corpus runs on every `go test`.
* **Round-trip property**: for 1,500 random file pairs (some without a final
  newline), with both variants and context sizes 0 to 3, `Parse(Write(diff))`
  applied to the old file must give back the new file exactly.
* **Golden test**: the CLI output must match `testdata/config.diff`.
* **Interop with GNU tools** (skipped if they aren't installed): GNU `patch`
  must apply our diffs, and `mdiff apply` must apply GNU `diff -u` output.
* Plus hunk-merging thresholds (checked against GNU), `-w`, offset apply,
  conflicts, parse errors and CLI exit codes.

Coverage: `myers` 94%, `unified` 98%, `cmd/mdiff` 87%.

## Build, run, test

```bash
make build                     # → bin/mdiff
make test                      # go test ./...
make vet                       # go vet + gofmt check
make fuzz                      # 30s of fuzzing
make bench                     # greedy vs linear benchmarks

bin/mdiff -U 1 old.txt new.txt
bin/mdiff -w -algorithm linear old.go new.go
git show HEAD:main.go | bin/mdiff - main.go
bin/mdiff apply -o patched.txt original.txt change.diff
```

### More example output

```
$ mdiff -U 0 testdata/config.old.yaml testdata/config.new.yaml
--- testdata/config.old.yaml
+++ testdata/config.new.yaml
@@ -2,2 +2,2 @@
-replicas: 2
-image: registry.local/checkout:1.4.0
+replicas: 3
+image: registry.local/checkout:1.5.0
@@ -9 +9 @@
-  FEATURE_FLAGS: "cart-v2"
+  FEATURE_FLAGS: "cart-v2,express-pay"
@@ -13,0 +14 @@
+  timeout: 2s

$ mdiff -stat testdata/config.old.yaml testdata/config.new.yaml
testdata/config.new.yaml: 4 insertion(s)(+), 3 deletion(s)(-), 1 hunk(s)
```

## Possible extensions

* **Patience or histogram diff.** Anchor on lines that are unique in both
  files first, for more readable diffs of reordered code. Git offers both.
* **Heuristics for huge D.** Cap the search cost the way GNU diff's
  `TOO_EXPENSIVE` does and accept a near-minimal script.
* **Directory and multi-file patches** (`diff -r`, `git diff` with many
  files) and rename detection.
* **Word- or character-level highlighting** inside changed lines, by running
  the same generic engine on tokens.
* **Three-way merge** (`diff3`), built on two diffs against a common
  ancestor.
