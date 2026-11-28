# 036 · Graph Route Planner

**Stack:** Python 3.10+ (standard library only), pytest · **Level:** Intermediate · **Area:** Algorithms

Plans routes across a small city map with three classic shortest-path
algorithms (Dijkstra, A* and Bellman-Ford), compares how much work each one
does, and draws the map and the chosen route as ASCII art in the terminal.

```
$ routeplanner route HB HL --no-color
      AP-----------------------SD-----------------------HL
     |                        / |                       #
     ...                                                #
MI--                  /           ---MU--               #
 |  ------           /      ------    |  ------         #
 |        ------    / ------          |        ------   #
  |             ---PK-                 |             ---ZO
     ...                                                #
LH-----------------CH----------------MK---              #   |
|                  | \\              |                  #  |
|                  |   \\            |               ###ST
|                  |     \\          |         ######
HB#################FM################OT##

Route Harbor -> Hillside
   1. HB -> FM via Dock Rd  (+3.6, total 3.6)
   2. FM -> OT via Dock Rd  (+3.6, total 7.2)
   3. OT -> ST via Rail Ave  (+4.11, total 11.31)
   4. ST -> ZO via Express Hwy  (+4.9, total 16.21)
   5. ZO -> HL via Hill Rd  (+6, total 22.21)
Total cost 22.21 over 5 hops.
[astar] work: 15, nodes explored: 15
```

(Rows trimmed. In a terminal the route is yellow, the endpoints are green and
roads are dimmed.)

```
$ routeplanner compare HB AP
algorithm     cost   hops  work  path
dijkstra      18.11  4     15    HB > LH > WB > MI > AP
astar         18.11  4     10    HB > LH > WB > MI > AP
bellman-ford  18.11  4     112   HB > LH > WB > MI > AP

$ routeplanner compare DEPOT HQ --map rebates
algorithm     cost  hops  work  path
dijkstra      -     -     -     n/a: dijkstra requires non-negative weights; use bellman-ford for this graph
astar         -     -     -     n/a: astar requires non-negative weights; use bellman-ford for this graph
bellman-ford  3     5     27    DEPOT > B > A > C > D > HQ
```

## The two bundled maps

* **`riverton`** has 17 intersections in a harbour city split by a river with
  two bridges. Weights are minutes of driving. It includes one-way streets and
  an *Express Hwy* that is faster than the straight-line distance would
  suggest. That road matters for A* (see below).
* **`rebates`** is a courier network whose costs are in dollars. A *paid
  pickup* edge has a negative weight. The cheapest route detours through it,
  and only Bellman-Ford can find that route.

You can load your own JSON map with `--map path/to/map.json`. The schema is
documented in [`loader.py`](src/routeplanner/loader.py).

## Concepts and design decisions

**One best-first core for Dijkstra and A\*.** Dijkstra is A* with `h = 0`, so
both functions call the same `_best_first` routine in
[`search.py`](src/routeplanner/search.py). This keeps the priority-queue logic
in one place. It also makes the comparison fair: any difference in work comes
from the heuristic alone, and a test confirms that A* with `zero` explores
exactly the same nodes, in the same order, as Dijkstra.

**Lazy deletion instead of decrease-key.** `heapq` has no decrease-key
operation. When a shorter distance is found, the search pushes a new entry and
skips the stale ones when they reach the top of the heap. That costs
`O(E log E)` instead of `O(E log V)`. The two are the same asymptotically
(`log E ≤ 2 log V`), and the code stays much simpler than an indexed heap.
A monotonic counter breaks ties, so the heap never compares node ids and
results are deterministic.

**A heuristic that is guaranteed to be admissible.** Straight-line distance is
admissible only when every edge weighs at least its geometric length. Riverton
breaks that rule because the Express Hwy is fast. A naive Euclidean A* would
therefore return wrong answers. `admissible_scale` finds the smallest
`weight / length` ratio over all edges, and `calibrated_euclidean` multiplies
by it. Every edge then satisfies `w(u,v) ≥ s·|uv|`, so by the triangle
inequality the heuristic is both admissible and consistent. The trade-off is
that a single fast road weakens the heuristic for the whole map. A* still
explores fewer nodes than Dijkstra here, but fewer than it would on a map
without a highway. Real routers fix this with landmarks (ALT) or contraction
hierarchies. A test shows that an inadmissible heuristic (`scale=50`) is
greedy: it is fast but not guaranteed to be optimal.

**Bellman-Ford with early exit and cycle extraction.** The algorithm stops as
soon as a round relaxes nothing, which makes the common case far cheaper than
`O(V·E)`. If all `V − 1` rounds keep improving, one more pass checks for a
negative cycle. When it finds one, it steps back `V` predecessors to land on
the cycle itself and raises `NegativeCycleError` with the actual cycle, which
is more useful than a bare "negative cycle exists". A negative cycle that the
source cannot reach is ignored.

**Fail loudly at the right layer.** Map files are validated in `loader.py`,
with errors such as `edges[3].weight must be a number`. The graph rejects
non-finite weights, self-loops and unknown nodes. Dijkstra and A* refuse
negative weights with a `NegativeWeightError` that suggests Bellman-Ford,
instead of silently returning a wrong answer. The CLI maps each case to an
exit code: 0 means a route was found, 1 means no route exists, and 2 means bad
input.

**Pure rendering.** `render()` turns `(graph, result, options)` into a string,
using Bresenham's line algorithm on a character canvas. The canvas halves the
y scale because terminal cells are about twice as tall as they are wide, and it
flips the y axis so that north is up. Because the renderer only returns text,
it is unit-tested directly, and colour is a separate opt-in layer.

**A registry drives the CLI.** `ALGORITHMS` maps names to functions with the
same signature `(graph, source, target) -> PathResult`. `--algo` choices and
the `compare` table both come from it, so adding an algorithm means writing a
single entry.

### Complexity

| Algorithm | Time | Negative weights | Notes |
|---|---|---|---|
| Dijkstra | `O((V + E) log V)` | ✗ | Settles nodes in cost order and stops at the target |
| A* | Same worst case, usually far less | ✗ | Explores fewer nodes the better `h` is |
| Bellman-Ford | `O(V·E)` worst case | ✓ | Early exit; detects and reports negative cycles |

## Architecture

```mermaid
flowchart LR
    JSON[map JSON] --> L[loader.py<br/>validation]
    L --> G[graph.py<br/>adjacency list + coords]
    G --> S[search.py<br/>best-first core]
    H[heuristics.py<br/>calibrated euclidean] --> S
    G --> BF[bellman_ford.py]
    S --> R[PathResult]
    BF --> R
    R --> V[render.py<br/>ASCII canvas + directions]
    CLI[cli.py] --> L & S & BF & V
```

## Build, run, test

```bash
cd projects/036-graph-route-planner
python -m venv .venv && . .venv/bin/activate
pip install -e '.[test]'

routeplanner nodes                       # list Riverton's intersections
routeplanner route HB HL                 # A* by default
routeplanner route HB HL --algo dijkstra --width 80
routeplanner compare MI UN
routeplanner route DEPOT HQ --map rebates --algo bellman-ford

pytest                                   # 81 tests, under a second
```

The package can also be run without installing it:
`PYTHONPATH=src python -m routeplanner route HB HL`.

### What the tests cover

* Every algorithm is cross-checked against an independent Floyd–Warshall
  implementation on 12 seeded random geometric graphs, every source/target
  pair. The reported cost must also equal the recomputed cost of the returned
  path.
* Bellman-Ford is checked against Floyd–Warshall on random graphs that
  contain negative edges but no negative cycles.
* Negative-cycle detection and the cycle that is reported.
* One-way streets, unreachable targets, and paths where the source equals the
  target.
* A* properties: it is never worse than Dijkstra, it is identical to Dijkstra
  with `h = 0`, the calibrated scale is a true lower bound, and an
  inadmissible heuristic can return a worse path.
* Loader validation messages, renderer geometry and colour output, and CLI
  exit codes.

## Possible extensions

* Bidirectional Dijkstra, and the ALT heuristic (A* with landmarks and the
  triangle inequality), to get a stronger heuristic than calibrated Euclidean.
* Johnson's algorithm: reweight once with Bellman-Ford, then run Dijkstra from
  every source for all-pairs paths on graphs with negative edges.
* Time-dependent weights, such as rush hour on the Express Hwy.
* An animation mode that replays `explored` frame by frame to show the search
  frontier growing.
* Loading real OpenStreetMap extracts and projecting latitude/longitude to
  planar coordinates.
