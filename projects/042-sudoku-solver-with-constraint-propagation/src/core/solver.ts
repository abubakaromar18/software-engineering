import { popcount } from "./bits.js";
import { assertBoard, findConflicts, type Board } from "./board.js";
import { emptyStats, Propagator, SearchState, type PropagationLevel, type SolverEvents, type SolveStats } from "./propagation.js";
import { CELL_COUNT } from "./topology.js";

export interface SolveOptions {
  /** Inference applied after every placement. Default `full`. */
  readonly propagation?: PropagationLevel;
  /** Stop after this many solutions. Default 1; use 2 to test uniqueness. */
  readonly maxSolutions?: number;
  /** Give up after visiting this many search nodes. Default: unlimited. */
  readonly nodeLimit?: number;
  /** Order in which a cell's candidates are tried. Default ascending; the generator randomizes it. */
  readonly digitOrder?: (cell: number, digits: number[]) => number[];
  /** Observer for placements and backtracks (used by the UI trace). */
  readonly events?: SolverEvents;
}

export type SolveStatus =
  /** At least one solution was found. */
  | "solved"
  /** The givens repeat a digit within a unit. */
  | "invalid"
  /** The givens are consistent locally but admit no solution. */
  | "unsolvable"
  /** `nodeLimit` was hit before the search finished. */
  | "aborted";

export interface SolveResult {
  readonly status: SolveStatus;
  readonly solutions: Board[];
  /** Cells involved in duplicate givens (only for `invalid`). */
  readonly conflicts: number[];
  readonly stats: SolveStats;
}

/**
 * Solves a puzzle by interleaving constraint propagation with depth-first
 * search.
 *
 * At each node the search branches on the unplaced cell with the fewest
 * candidates (the "minimum remaining values" heuristic): it has the lowest
 * branching factor and is the most likely to expose a contradiction early.
 */
export function solve(board: Board, options: SolveOptions = {}): SolveResult {
  assertBoard(board);
  const stats = emptyStats();
  const conflicts = findConflicts(board);
  if (conflicts.length > 0) return { status: "invalid", solutions: [], conflicts, stats };

  const maxSolutions = options.maxSolutions ?? 1;
  if (!Number.isInteger(maxSolutions) || maxSolutions < 1) throw new RangeError("maxSolutions must be a positive integer");

  const events = options.events ?? {};
  const propagator = new Propagator(options.propagation ?? "full", stats, events);
  const order = options.digitOrder ?? ((_cell: number, digits: number[]) => digits);
  const nodeLimit = options.nodeLimit ?? Number.POSITIVE_INFINITY;
  const solutions: Board[] = [];
  let aborted = false;

  const root = SearchState.empty();
  for (let cell = 0; cell < CELL_COUNT; cell++) {
    const given = board[cell] ?? 0;
    if (given !== 0 && !propagator.assign(root, cell, given, "given")) {
      return { status: "unsolvable", solutions, conflicts: [], stats };
    }
  }

  /** Returns true when the search should stop (enough solutions, or aborted). */
  const search = (state: SearchState, depth: number): boolean => {
    stats.nodes++;
    stats.maxDepth = Math.max(stats.maxDepth, depth);
    if (stats.nodes > nodeLimit) {
      aborted = true;
      return true;
    }

    const cell = pickCell(state);
    if (cell < 0) {
      solutions.push(state.toBoard());
      return solutions.length >= maxSolutions;
    }

    const digits = order(cell, state.candidatesOf(cell));
    const isChoice = digits.length > 1;
    for (const digit of digits) {
      if (isChoice) stats.guesses++;
      const child = state.clone();
      if (propagator.assign(child, cell, digit, isChoice ? "guess" : "forced") && search(child, depth + 1)) {
        return true;
      }
      stats.backtracks++;
      events.backtrack?.(cell, digit, state.toBoard());
    }
    return false;
  };

  search(root, 0);

  const status = aborted ? "aborted" : solutions.length > 0 ? "solved" : "unsolvable";
  return { status, solutions, conflicts: [], stats };
}

/** Minimum-remaining-values: the unplaced cell with the fewest candidates, or -1 if none. */
function pickCell(state: SearchState): number {
  let best = -1;
  let bestCount = 10;
  for (let cell = 0; cell < CELL_COUNT; cell++) {
    if (state.placed[cell]) continue;
    const count = popcount(state.candidates[cell] ?? 0);
    if (count < bestCount) {
      best = cell;
      bestCount = count;
      if (count <= 1) break; // forced move; nothing can beat it
    }
  }
  return best;
}

/**
 * Counts solutions up to `limit` (default 2, which is all a uniqueness check
 * needs). Returns 0 for invalid or unsolvable puzzles.
 */
export function countSolutions(board: Board, limit = 2): number {
  return solve(board, { maxSolutions: limit }).solutions.length;
}

export function hasUniqueSolution(board: Board): boolean {
  return countSolutions(board, 2) === 1;
}
