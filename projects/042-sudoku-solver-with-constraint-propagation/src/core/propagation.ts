import { ALL_DIGITS, bit, digitsOf, isSingle, soleDigit } from "./bits.js";
import type { Board } from "./board.js";
import { CELL_COUNT, PEERS, UNITS_OF } from "./topology.js";

/**
 * How much inference runs after each placement.
 *
 *  - `forward-checking`: remove the placed digit from peers; detect empty cells.
 *  - `naked-singles`:    also place any cell reduced to one candidate.
 *  - `full`:             also place a digit that has one possible cell left in a unit.
 *
 * The levels exist to make the propagation-vs-search trade-off measurable
 * (see `npm run bench`); `full` is the sensible default.
 */
export type PropagationLevel = "forward-checking" | "naked-singles" | "full";

export const PROPAGATION_LEVELS: readonly PropagationLevel[] = ["forward-checking", "naked-singles", "full"];

/** Why a digit was placed. Drives the UI trace and hint explanations. */
export type PlacementReason = "given" | "naked-single" | "hidden-single" | "forced" | "guess";

export interface SolverEvents {
  /** A cell was fixed to `digit`. */
  place?(cell: number, digit: number, reason: PlacementReason): void;
  /** The branch `cell = digit` failed; `board` is the placed state to return to. */
  backtrack?(cell: number, digit: number, board: Board): void;
}

/** Mutable counters shared by propagation and search for one solve. */
export interface SolveStats {
  /** Search nodes visited (including the root). */
  nodes: number;
  /** Branches taken at nodes that had a real choice (2+ candidates). */
  guesses: number;
  /** Branches that failed and were undone. */
  backtracks: number;
  /** Cells fixed by any means, summed over every branch explored. */
  placements: number;
  /** Candidate removals, summed over every branch explored. */
  eliminations: number;
  /** Deepest search level reached. */
  maxDepth: number;
}

export function emptyStats(): SolveStats {
  return { nodes: 0, guesses: 0, backtracks: 0, placements: 0, eliminations: 0, maxDepth: 0 };
}

/**
 * A search node: candidate masks plus which cells are *placed*.
 *
 * "Placed" is tracked separately from "has one candidate" because with
 * forward checking a cell can shrink to one candidate without that digit
 * having been removed from its peers yet. Only placed cells are trusted
 * when reading a solution.
 */
export class SearchState {
  private constructor(
    readonly candidates: Uint16Array,
    readonly placed: Uint8Array,
  ) {}

  static empty(): SearchState {
    return new SearchState(new Uint16Array(CELL_COUNT).fill(ALL_DIGITS), new Uint8Array(CELL_COUNT));
  }

  clone(): SearchState {
    return new SearchState(this.candidates.slice(), this.placed.slice());
  }

  /** Placed digits as a board; unplaced cells read as 0. */
  toBoard(): number[] {
    return Array.from(this.candidates, (mask, cell) => (this.placed[cell] ? soleDigit(mask) : 0));
  }

  candidatesOf(cell: number): number[] {
    return digitsOf(this.candidates[cell] ?? 0);
  }
}

/**
 * Applies placements and their consequences to a SearchState.
 *
 * Every operation returns `false` as soon as it detects a contradiction (a
 * cell with no candidates, or a digit with no place in a unit). The state is
 * then garbage and the caller discards it; search always works on a clone,
 * which is simpler and faster here than an undo log.
 */
export class Propagator {
  private readonly nakedSingles: boolean;
  private readonly hiddenSingles: boolean;

  constructor(
    level: PropagationLevel,
    private readonly stats: SolveStats,
    private readonly events: SolverEvents = {},
  ) {
    this.nakedSingles = level !== "forward-checking";
    this.hiddenSingles = level === "full";
  }

  /** Fixes `cell` to `digit`, then propagates. */
  assign(s: SearchState, cell: number, digit: number, reason: PlacementReason): boolean {
    const b = bit(digit);
    const current = s.candidates[cell] ?? 0;
    if (!(current & b)) return false;
    if (s.placed[cell]) return true; // already placed with this digit

    s.candidates[cell] = b;
    s.placed[cell] = 1;
    const removed = current & ~b;
    this.stats.eliminations += digitsOf(removed).length;
    this.onPlaced(cell, digit, reason);
    return this.removeFromPeers(s, cell, digit) && this.checkUnitsAfterRemoval(s, cell, removed);
  }

  /** Removes `digit` from `cell`'s candidates, then propagates. */
  private eliminate(s: SearchState, cell: number, digit: number): boolean {
    const b = bit(digit);
    const current = s.candidates[cell] ?? 0;
    if (!(current & b)) return true;
    const next = current & ~b;
    if (next === 0) return false;

    s.candidates[cell] = next;
    this.stats.eliminations++;

    if (this.nakedSingles && isSingle(next) && !s.placed[cell]) {
      const sole = soleDigit(next);
      s.placed[cell] = 1;
      this.onPlaced(cell, sole, "naked-single");
      if (!this.removeFromPeers(s, cell, sole)) return false;
    }
    return this.checkUnitsAfterRemoval(s, cell, b);
  }

  private removeFromPeers(s: SearchState, cell: number, digit: number): boolean {
    for (const peer of PEERS[cell] ?? []) {
      if (!this.eliminate(s, peer, digit)) return false;
    }
    return true;
  }

  /**
   * After digits leave `cell`, each of its units may have lost the last-but-one
   * home for one of them (hidden single) or its last home (contradiction).
   */
  private checkUnitsAfterRemoval(s: SearchState, cell: number, removedMask: number): boolean {
    if (!this.hiddenSingles) return true;
    for (const digit of digitsOf(removedMask)) {
      const b = bit(digit);
      for (const unit of UNITS_OF[cell] ?? []) {
        let home = -1;
        let homes = 0;
        for (const c of unit) {
          if ((s.candidates[c] ?? 0) & b) {
            home = c;
            if (++homes > 1) break;
          }
        }
        if (homes === 0) return false;
        if (homes === 1 && !s.placed[home] && !this.assign(s, home, digit, "hidden-single")) return false;
      }
    }
    return true;
  }

  private onPlaced(cell: number, digit: number, reason: PlacementReason): void {
    this.stats.placements++;
    this.events.place?.(cell, digit, reason);
  }
}
