import { countGivens, type Board } from "./board.js";
import { mulberry32, shuffled } from "./random.js";
import { hasUniqueSolution, solve } from "./solver.js";
import { CELL_COUNT } from "./topology.js";

export interface GenerateOptions {
  /** Seed for reproducible output. */
  readonly seed: number;
  /** Stop removing clues once the puzzle is down to this many. Default 26; at least 17. */
  readonly targetGivens?: number;
  /** Remove clues in 180-degree-rotational pairs, as published puzzles do. Default true. */
  readonly symmetric?: boolean;
}

export interface GeneratedPuzzle {
  readonly puzzle: Board;
  readonly solution: Board;
  readonly seed: number;
}

/** No 16-clue Sudoku has a unique solution (McGuire et al., 2012). */
const MIN_GIVENS = 17;

/**
 * Generates a puzzle with exactly one solution.
 *
 *  1. Fill an empty grid by search with randomized digit order.
 *  2. Visit cells in random order and blank each one (and its symmetric
 *     partner); keep the removal only if the solution is still unique.
 *
 * Each removal costs one uniqueness check (a solve that looks for two
 * solutions); propagation keeps those fast enough for interactive use.
 */
export function generate(options: GenerateOptions): GeneratedPuzzle {
  const targetGivens = options.targetGivens ?? 26;
  if (!Number.isInteger(targetGivens) || targetGivens < MIN_GIVENS || targetGivens > CELL_COUNT) {
    throw new RangeError(`targetGivens must be an integer in [${MIN_GIVENS}, ${CELL_COUNT}]`);
  }
  const symmetric = options.symmetric ?? true;
  const random = mulberry32(options.seed);

  const filled = solve(new Array<number>(CELL_COUNT).fill(0), {
    digitOrder: (_cell, digits) => shuffled(digits, random),
  });
  const solution = filled.solutions[0];
  if (!solution) throw new Error("failed to fill an empty grid"); // unreachable: an empty grid is always solvable

  const puzzle = solution.slice();
  const cells = Array.from({ length: CELL_COUNT }, (_, i) => i);
  for (const cell of shuffled(cells, random)) {
    if (countGivens(puzzle) <= targetGivens) break;
    if (puzzle[cell] === 0) continue;

    const partner = CELL_COUNT - 1 - cell;
    const group = symmetric && partner !== cell ? [cell, partner] : [cell];
    const saved = group.map((c) => puzzle[c] ?? 0);
    for (const c of group) puzzle[c] = 0;
    if (!hasUniqueSolution(puzzle)) group.forEach((c, i) => (puzzle[c] = saved[i] ?? 0));
  }

  return { puzzle, solution, seed: options.seed };
}
