# 042 · Sudoku Solver with Constraint Propagation

A TypeScript Sudoku engine that interleaves **constraint propagation** (naked and hidden singles) with **depth-first search** using the *minimum remaining values* heuristic. Around it sit a uniqueness-preserving **puzzle generator**, a **difficulty rater**, a **CLI** and a dependency-free **browser UI** that can animate the solver's reasoning step by step.

The solver core has no dependencies and no I/O, so the same modules run in Node (CLI, tests) and in the browser (the UI imports the compiled ES modules directly, with no bundler).

| | |
|---|---|
| Stack | TypeScript 5 (strict), Node ≥ 18, Vitest, plain DOM |
| Level | Intermediate |
| Area | Algorithms: constraint satisfaction, backtracking search |

## What it does

- **Solves** any 9×9 Sudoku, from trivial up to 17-clue minimal puzzles, typically in a few milliseconds.
- **Classifies** inputs: `solved`, `invalid` (duplicate givens, with the offending cells), `unsolvable`, or `aborted` (node limit).
- **Counts solutions** up to a limit, which is how uniqueness is checked.
- **Generates** puzzles with exactly one solution from a seed, with optional rotational symmetry.
- **Rates** difficulty by the weakest technique that cracks the puzzle.
- **Explains**: the UI gives hints that name the rule ("r1c6 must be 1, hidden single") and replays every placement and backtrack.
- **Benchmarks** three propagation strengths against each other, so the trade-off can be measured.

## Concepts demonstrated

### Constraint propagation + search
Sudoku is a constraint satisfaction problem: 81 variables, domain {1..9}, and an all-different constraint on each of the 27 units. The solver keeps a candidate set per cell and, after every placement, propagates until nothing changes:

| Rule | Meaning | Level |
|---|---|---|
| Forward checking | A placed digit is removed from its 20 peers; an empty candidate set is a contradiction | all |
| Naked single | A cell with one candidate left is placed | `naked-singles`, `full` |
| Hidden single | A digit with one possible cell left in a unit is placed there | `full` |
| Unit check | A digit with *no* possible cell in a unit is a contradiction | `full` |

When propagation stalls, the search branches on the unplaced cell with the **fewest candidates (MRV)**. That cell has the lowest branching factor and is the most likely to fail fast. Each branch works on a **clone** of the state, so backtracking is "throw the clone away".

### The propagation vs. search trade-off, measured
`npm run bench` (numbers from one run; times vary by machine):

```
puzzle   level             status       nodes   guesses        ms
easy     forward-checking  solved          50         0       1.3
easy     full              solved           1         0       1.8
hard     forward-checking  solved        9180      1850      28.5
hard     naked-singles     solved         929      1850       8.0
hard     full              solved          90       172       5.9
minimal  forward-checking  solved      373555    114039    2403.3
minimal  naked-singles     solved       57024    114039     670.9
minimal  full              solved           4         4       0.2
```

What the table shows:
- **Naked singles shrink nodes but not guesses.** With forward checking, MRV already picks one-candidate cells first, so the *choice* tree is the same; naked singles only fold those forced moves into propagation. That is cheaper, but it doesn't prune the tree.
- **Hidden singles change the search tree.** They detect "digit 7 has nowhere to go in this box" early, which forward checking can't see until much later. On the 17-clue puzzle, that turns 114,039 guesses into 4.
- **More inference costs more per node.** On easy puzzles `full` can be slightly *slower* than `naked-singles`, because its unit scans find nothing new. Stronger rules (naked pairs, X-wings) would continue this curve: fewer nodes, but more work per node.

### Data representation
Candidates are **9-bit masks in a `Uint16Array(81)`**. Set operations are single bitwise instructions, cloning a search node copies 162 bytes, and the peer/unit topology is precomputed once at module load. A separate `placed` array distinguishes "has one candidate" from "committed to peers". This matters for the forward-checking level, where a cell can shrink to one candidate before its digit has been removed from its peers.

### Engineering
- **Layering:** `core/` (pure algorithms) ← `web/session.ts` (UI state, pure, unit-tested) ← `web/app.ts` (DOM wiring only). The server and CLI are separate thin adapters.
- **Observer hooks:** the solver emits `place(cell, digit, reason)` and `backtrack(cell, digit, board)` events. The UI trace, hints and tests all build on these, and the solver knows nothing about any of them.
- **Dependency injection:** the CLI's `run(argv, io)` receives `out/err/readFile/now`, so every command is tested in-process with no subprocesses or temp files.
- **Determinism:** the generator uses a seeded PRNG (Mulberry32) and Fisher–Yates shuffle, so puzzles are reproducible and testable.
- **Defensive I/O:** board parsing validates length and characters. The static server resolves paths *before* its containment check (so encoded `..%2F` traversal fails), serves only an allow-list of extensions, rejects non-GET methods, and sends `nosniff`.
- **Configuration** via environment variables, parsed by a pure `loadConfig(env)`.

### Design decisions and trade-offs
- **Clone vs. undo log.** Cloning is O(81) per branch but trivially correct. An undo trail would save allocation but complicate every propagation rule. At these sizes cloning wins on clarity.
- **Recursive propagation.** Like Norvig's solver, `assign`/`eliminate` recurse into consequences. Depth is bounded by the 81 cells, so stack use is safe, and the code mirrors the rules directly. A work-queue version would be easier to instrument but longer.
- **Difficulty from techniques, not clue count.** Ratings follow the weakest technique that solves the puzzle (see [`rating.ts`](src/core/rating.ts)). This matches human experience better than counting givens, but it ignores advanced human techniques. Some "expert" ratings would be "hard" for a solver that knows pairs.
- **Solving in the browser.** Even the 17-clue puzzle takes under 1 ms, so the server is a static file server with no API. The UI caps animation traces at 5,000 steps and the search at 200,000 nodes to stay responsive on pathological inputs.
- **No bundler.** `tsc` emits ES modules that the browser imports as-is. That keeps the toolchain tiny, at the cost of a handful of extra HTTP requests.

## Architecture

```mermaid
flowchart LR
  subgraph core["src/core (pure, no I/O)"]
    bits[bits.ts<br/>9-bit masks] --> prop
    topo[topology.ts<br/>units & peers] --> prop
    prop[propagation.ts<br/>SearchState + Propagator] --> solver[solver.ts<br/>MRV search, counting]
    board[board.ts<br/>parse/format/conflicts] --> solver
    solver --> gen[generator.ts]
    solver --> rate[rating.ts]
    rnd[random.ts] --> gen
  end
  solver --> session[web/session.ts<br/>UI state, hints, traces]
  session --> app[web/app.ts<br/>DOM only]
  core --> cli[cli-run.ts]
  static[server/static-server.ts] -. serves .-> app
```

```
src/
  core/          solver engine (also the library entry: core/index.ts)
  web/           session.ts (testable UI logic) + app.ts (DOM)
  server/        static file server + config
  cli-run.ts     CLI commands, I/O injected
  cli.ts         process entry point
public/          index.html, styles.css
test/            Vitest suites (71 tests)
```

## Build, run, test

```bash
npm install
npm test                 # 71 tests
npm run coverage         # ~98% statements
npm run typecheck

npm run build
npm start                # UI at http://127.0.0.1:8042/  (HOST, PORT env vars)
npm run bench            # propagation-level comparison
node dist/cli.js solve --sample hard --count
```

### CLI

```
sudoku solve <puzzle | --file PATH | --sample NAME> [--level LEVEL] [--count]
sudoku rate  <puzzle | --file PATH | --sample NAME>
sudoku generate [--seed N] [--givens N] [--no-symmetry]
sudoku bench [--level LEVEL]
```

Exit codes: `0` success, `1` invalid/unsolvable input or I/O error, `2` usage error.

```
$ node dist/cli.js solve --sample minimal --count
2 3 7 | 8 4 1 | 5 6 9
1 8 6 | 7 9 5 | 2 4 3
...
time 7.94 ms | nodes 4 | guesses 4 | backtracks 1 | max depth 3
solution is unique

$ node dist/cli.js generate --seed 2026
. 5 . | 1 . . | . 9 .
...
seed 2026 | givens 30 | medium (needs hidden singles, but no guessing)
```

### Library

```ts
import { parseBoard, solve, hasUniqueSolution, generate, rate } from "./dist/core/index.js";

const puzzle = parseBoard("4.....8.5.3..........7......2.....6.....8.4......1.......6.3.7.5..2.....1.4......");
const { status, solutions, stats } = solve(puzzle, { propagation: "full" });
hasUniqueSolution(puzzle);              // true
generate({ seed: 42, targetGivens: 25 }); // { puzzle, solution, seed }
```

### UI

Pick a sample or generate a puzzle, type entries (arrow keys move), and use **Hint** for a deduced cell with its rule, **Animate solve** to watch placements (naked/hidden singles, guesses) and backtracks, or **Solve**. Conflicting entries are highlighted. Puzzles can be imported and exported as 81-character lines.

## Testing approach

- **Unit tests** construct precise positions to show each rule firing at the right level and not below it: a naked single at r1c9, and a hidden single at r1c3 that still has 9 candidates.
- **Property-style checks:** every solution is validated independently (`isSolved`, `respectsGivens`), all propagation levels must agree, stronger levels must explore fewer nodes, and generated puzzles must be unique for several seeds.
- **Edge cases:** duplicate givens, puzzles that are locally consistent but unsolvable (refuted only by search), empty grids (multiple solutions), node-limit aborts and bad CLI arguments.
- **Replay test:** applying the UI trace step by step must reproduce the reported solution exactly.
- **HTTP tests** start the static server on an ephemeral port and probe traversal, 404s and 405s.

## Possible extensions

- More human techniques (naked/hidden pairs, pointing pairs, X-wing) with a richer, technique-based rating and step explanations.
- Dancing Links (Algorithm X) as an alternative exact-cover engine, benchmarked against this solver.
- Run the solver in a Web Worker so pathological puzzles never block the UI thread.
- Generalise the topology to N²×N² grids (16×16) and variants (Killer, diagonal).
- Pencil-mark mode in the UI showing live candidate sets.
