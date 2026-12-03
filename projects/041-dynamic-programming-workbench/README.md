# Dynamic Programming Workbench

Three classic dynamic programming problems (**0/1 knapsack**, **edit distance** and **longest increasing subsequence**), each solved in three styles: top-down memoization, bottom-up tabulation, and a space- or time-optimised variant. A small harness cross-checks that every variant gives the same answer, then times them side by side.

Pure Python 3.10+, no runtime dependencies.

## What it demonstrates

| Concept | Where |
|---|---|
| One recurrence, several evaluation strategies | every module under `problems/` starts with the recurrence in its docstring; the solvers differ only in evaluation order |
| Top-down memoization (`functools.lru_cache`) | `memoized` in each problem; a fresh cache per call keeps timings fair |
| Bottom-up tabulation and **answer reconstruction** | `tabulated` walks the table back to recover the chosen items, the edit script, or the subsequence |
| Space optimisation | `knapsack.space_optimized` (one row, iterated right-to-left), `edit_distance.two_row` |
| Beating the quadratic DP | `lis.patience`: O(n log n) with `bisect_left` |
| Safe deep recursion | `recursion.recursion_depth` raises the recursion limit temporarily and always restores it |
| Testing against an oracle | `tests/oracles.py` has brute-force solvers; randomised tests compare every DP variant against them |
| Dependency injection for testability | `timing.benchmark` takes a `clock`, so tests use a deterministic fake clock |
| Registry / open–closed design | `registry.py` is the only place that knows which problems exist; CLI, benchmarks and tests iterate over it |

## Architecture

```mermaid
flowchart LR
    CLI[cli.py] --> REG[registry.py<br/>Problem + Solver metadata<br/>input generators]
    CLI --> TIM[timing.py<br/>benchmark + cross-check]
    CLI --> REP[report.py<br/>text tables]
    TIM --> REG
    REG --> K[problems/knapsack.py]
    REG --> E[problems/edit_distance.py]
    REG --> L[problems/lis.py]
    K & E & L --> REC[recursion.py]
```

Each `Problem` bundles its solvers, a seeded random-instance generator (`make_args(size, rng)`) and an `answer` projection: the part of a result every solver must agree on. The optimised solvers return less (no reconstruction), so the projection compares only the value, distance or length.

## Design decisions and trade-offs

- **Reconstruction vs memory.** `space_optimized` and `two_row` cut memory from O(nW) / O(mn) to a single row, but throw away the information needed to rebuild the solution, so they return `chosen=None` / `script=None`. That is the trade-off itself, encoded in the result type. (Hirschberg's algorithm gets both; see Extensions.)
- **Memoization is lazy but expensive per state.** Top-down knapsack only visits states reachable from `(0, W)`, which can be far fewer than the full table. In CPython, though, each visited state costs a Python function call plus a cache lookup, while tabulation runs a tight loop over lists. On these random inputs tabulation is roughly 4–6× faster (see below).
- **Recursion depth is real.** Memoized solvers recurse up to n (knapsack, LIS) or m+n (edit distance) frames deep. The context manager raises the limit only for the duration of the call. The alternative, rewriting with an explicit stack, would hide the recurrence this project is meant to show.
- **Strictly increasing LIS.** `bisect_left` makes equal values replace a pile top instead of extending it; `[7, 7, 7]` has LIS 1. Switching to `bisect_right` would give longest *non-decreasing* subsequence.
- **Fail loudly on disagreement.** The benchmark refuses to print timings if solvers disagree, because a fast wrong answer is a bug, not a result.
- **Median and best of N repeats.** The median resists scheduler noise. `best_s` is kept in the data for anyone who wants the lower bound.

## Build, run, test

```bash
cd projects/041-dynamic-programming-workbench
python -m venv .venv && . .venv/bin/activate
pip install -e '.[test]'
pytest                      # 186 tests
```

Without installing: `cd src && python -m dpbench ...`, and `python -m pytest` from the project root.

## Usage

```text
$ dpbench solve knapsack --capacity 10 5:10 4:40 6:30 3:50
best value 90 using weight 7/10
items: #1 (4:40), #3 (3:50)

$ dpbench solve edit-distance kitten sitting
distance 3
  substitute k -> s
  substitute e -> i
  insert     - -> g

$ dpbench solve lis 10 9 2 5 3 7 101 18
length 4: 2 3 7 18

$ dpbench list                # solvers with their style and complexity
```

### Timing comparison

`dpbench compare <problem> --sizes ... --repeats N --seed S` (sample output from one run; absolute numbers depend on your machine):

```text
lis: Longest strictly increasing subsequence
size = length of the random integer sequence; medians, slowdown vs fastest

size  answer   memoized (ms)  tabulated (ms)  patience (ms)   fastest
----  ------  --------------  --------------  -------------  --------
 100      18    0.87 (30.6x)    0.35 (12.3x)    0.03 (1.0x)  patience
 200      28    3.14 (61.5x)    1.37 (26.8x)    0.05 (1.0x)  patience
 400      33  12.12 (106.3x)    5.49 (48.2x)    0.11 (1.0x)  patience
 800      55  42.58 (268.7x)  16.72 (105.5x)    0.16 (1.0x)  patience
```

```text
knapsack: 0/1 knapsack: maximise value within a weight capacity
size = number of items (capacity = half the total weight); medians, slowdown vs fastest

size  answer    memoized (ms)  tabulated (ms)  space-optimized (ms)          fastest
----  ------  ---------------  --------------  --------------------  ---------------
 100    4184     16.50 (5.1x)     4.47 (1.4x)           3.21 (1.0x)  space-optimized
 200    8122     73.97 (5.5x)    20.43 (1.5x)          13.40 (1.0x)  space-optimized
 400   16069    532.29 (5.6x)    95.54 (1.0x)          95.55 (1.0x)        tabulated
 800   33067  2,701.90 (9.4x)   469.40 (1.6x)         286.15 (1.0x)  space-optimized
```

What the numbers show:

- **LIS:** doubling n roughly quadruples the two O(n²) solvers but only doubles patience sorting. The gap widens as n grows, which is what the asymptotics predict.
- **Knapsack / edit distance:** all three variants share the same asymptotic cost, so the differences come from constant factors: function-call overhead for memoization, and allocation and cache behaviour for full tables versus one or two rows.

## Project layout

```
src/dpbench/
  problems/knapsack.py       memoized · tabulated · space_optimized
  problems/edit_distance.py  memoized · tabulated · two_row  (+ edit script, apply_script)
  problems/lis.py            memoized · tabulated · patience
  registry.py                problem/solver metadata and input generators
  timing.py                  benchmark harness with cross-checking
  report.py                  text table rendering
  recursion.py               scoped recursion-limit guard
  cli.py                     argparse front end
tests/                       unit, oracle-based randomised, and CLI tests
```

## Possible extensions

- Hirschberg's algorithm: edit script in O(min(m, n)) space via divide and conquer.
- Unbounded knapsack, and a branch-and-bound solver for large capacities where O(nW) blows up.
- Weighted edit costs (e.g. transpositions for Damerau–Levenshtein).
- Plot growth curves (matplotlib) and fit the empirical exponent to check the complexity.
- Memory profiling with `tracemalloc` alongside the timings.
