import { findConflicts, isSolved, type Board } from "../core/board.js";
import type { PlacementReason, PropagationLevel, SolveStats } from "../core/propagation.js";
import { solve, type SolveStatus } from "../core/solver.js";
import { CELL_COUNT } from "../core/topology.js";

/** One frame of an animated solve. */
export type TraceStep =
  | { readonly kind: "place"; readonly cell: number; readonly digit: number; readonly reason: PlacementReason }
  /** A branch failed: show `board` again (the state before the failed guess). */
  | { readonly kind: "backtrack"; readonly cell: number; readonly digit: number; readonly board: Board };

export interface Trace {
  readonly steps: TraceStep[];
  /** True when the trace was cut at `maxSteps`; the final board is still correct. */
  readonly truncated: boolean;
  readonly status: SolveStatus;
  readonly solution: Board | null;
  readonly stats: SolveStats;
}

export type Hint =
  | { readonly kind: "deduced"; readonly cell: number; readonly digit: number; readonly reason: "naked-single" | "hidden-single" }
  | { readonly kind: "from-solution"; readonly cell: number; readonly digit: number }
  | { readonly kind: "none"; readonly message: string };

/**
 * UI-independent state of a puzzle being played: which cells are givens,
 * what the player has entered, and solver-backed helpers.
 *
 * Keeping this free of DOM code means every behaviour the page offers is
 * unit-tested; `app.ts` only translates events and renders.
 */
export class PuzzleSession {
  private readonly cells: number[];
  private readonly givens: readonly boolean[];

  constructor(puzzle: Board) {
    if (puzzle.length !== CELL_COUNT) throw new RangeError(`puzzle must have ${CELL_COUNT} cells`);
    this.cells = puzzle.slice();
    this.givens = puzzle.map((v) => v !== 0);
  }

  get board(): Board {
    return this.cells;
  }

  isGiven(cell: number): boolean {
    return this.givens[cell] === true;
  }

  /** Sets a player entry (0 clears it). Givens are read-only. */
  setCell(cell: number, digit: number): void {
    if (!Number.isInteger(cell) || cell < 0 || cell >= CELL_COUNT) throw new RangeError(`no such cell: ${cell}`);
    if (!Number.isInteger(digit) || digit < 0 || digit > 9) throw new RangeError(`invalid digit: ${digit}`);
    if (this.isGiven(cell)) throw new Error("cannot change a given");
    this.cells[cell] = digit;
  }

  /** Removes all player entries, keeping the givens. */
  reset(): void {
    for (let cell = 0; cell < CELL_COUNT; cell++) if (!this.isGiven(cell)) this.cells[cell] = 0;
  }

  conflicts(): number[] {
    return findConflicts(this.cells);
  }

  isSolved(): boolean {
    return isSolved(this.cells);
  }

  /** The puzzle as originally given, without player entries. */
  givenBoard(): number[] {
    return this.cells.map((v, i) => (this.isGiven(i) ? v : 0));
  }

  /**
   * Records every placement and backtrack while solving from the givens, so
   * the page can replay the solver's reasoning step by step.
   */
  trace(propagation: PropagationLevel, maxSteps = 5_000): Trace {
    const steps: TraceStep[] = [];
    let truncated = false;
    const push = (step: TraceStep): void => {
      if (steps.length < maxSteps) steps.push(step);
      else truncated = true;
    };
    const result = solve(this.givenBoard(), {
      propagation,
      nodeLimit: 200_000,
      events: {
        place: (cell, digit, reason) => {
          if (reason !== "given") push({ kind: "place", cell, digit, reason });
        },
        backtrack: (cell, digit, board) => push({ kind: "backtrack", cell, digit, board }),
      },
    });
    return { steps, truncated, status: result.status, solution: result.solutions[0] ?? null, stats: result.stats };
  }

  /**
   * Suggests one empty cell. Prefers a cell that follows by pure logic from
   * the current board (and says which rule), falling back to revealing a cell
   * of the solution when only guessing would make progress.
   */
  hint(): Hint {
    if (this.conflicts().length > 0) return { kind: "none", message: "Fix the highlighted conflicts first." };
    if (this.isSolved()) return { kind: "none", message: "The puzzle is already solved." };

    // Root propagation runs before the first branch, so any single reported
    // before the first guess follows from the current board by logic alone.
    // Singles found after a guess are conditional on it and must be ignored.
    let deduced: Hint | null = null;
    let branched = false;
    const result = solve(this.cells, {
      events: {
        place: (cell, digit, reason) => {
          if (reason === "guess" || reason === "forced") branched = true;
          if (branched || deduced || this.cells[cell] !== 0) return;
          if (reason === "naked-single" || reason === "hidden-single") deduced = { kind: "deduced", cell, digit, reason };
        },
      },
    });
    const solution = result.solutions[0];
    if (!solution) return { kind: "none", message: "No solution from here - an entry is wrong." };
    if (deduced) return deduced;

    const cell = this.cells.findIndex((v) => v === 0);
    return { kind: "from-solution", cell, digit: solution[cell] ?? 0 };
  }
}
