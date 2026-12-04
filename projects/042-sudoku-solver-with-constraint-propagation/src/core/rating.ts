import type { Board } from "./board.js";
import { solve } from "./solver.js";

export type Difficulty = "easy" | "medium" | "hard" | "expert";

export interface Rating {
  readonly difficulty: Difficulty;
  /** Guesses needed with full propagation. */
  readonly guesses: number;
  readonly explanation: string;
}

/** Above this many guesses (with full propagation) a puzzle is rated expert. */
const HARD_GUESS_LIMIT = 10;

/**
 * Rates a solvable puzzle by the weakest technique that cracks it:
 *  - easy:   naked singles alone, no guessing
 *  - medium: needs hidden singles, still no guessing
 *  - hard:   needs a little search
 *  - expert: needs substantial search
 *
 * This mirrors how humans experience difficulty better than clue count does,
 * though it ignores advanced human techniques (pairs, X-wings, ...).
 */
export function rate(board: Board): Rating {
  const naked = solve(board, { propagation: "naked-singles" });
  if (naked.status !== "solved") throw new RangeError(`cannot rate a puzzle that is ${naked.status}`);
  if (naked.stats.guesses === 0) {
    return { difficulty: "easy", guesses: 0, explanation: "solvable with naked singles alone" };
  }
  const { guesses } = solve(board, { propagation: "full" }).stats;
  if (guesses === 0) return { difficulty: "medium", guesses, explanation: "needs hidden singles, but no guessing" };
  if (guesses <= HARD_GUESS_LIMIT) return { difficulty: "hard", guesses, explanation: `needs ${guesses} guess(es)` };
  return { difficulty: "expert", guesses, explanation: `needs ${guesses} guesses` };
}
