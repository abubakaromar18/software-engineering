import { CELL_COUNT, PEERS, SIZE } from "./topology.js";

/**
 * A puzzle or solution: 81 numbers in row-major order, 0 meaning "empty".
 * Boards are plain arrays so they serialize to JSON and cross the
 * worker/DOM/HTTP boundaries without conversion.
 */
export type Board = readonly number[];

export class PuzzleFormatError extends Error {
  override readonly name = "PuzzleFormatError";
}

const SEPARATORS = /[\s|+\-]/;

/**
 * Parses the common text encodings of a Sudoku:
 *   - an 81-character line: "53..7....6..195..." (`.`, `0` or `_` for empty)
 *   - a pretty-printed grid where `|`, `-`, `+` and whitespace are decoration.
 */
export function parseBoard(text: string): number[] {
  const cells: number[] = [];
  for (const ch of text) {
    if (ch >= "1" && ch <= "9") cells.push(Number(ch));
    else if (ch === "." || ch === "0" || ch === "_") cells.push(0);
    else if (!SEPARATORS.test(ch)) throw new PuzzleFormatError(`unexpected character ${JSON.stringify(ch)}`);
  }
  if (cells.length !== CELL_COUNT) {
    throw new PuzzleFormatError(`expected ${CELL_COUNT} cells, found ${cells.length}`);
  }
  return cells;
}

/** Validates the shape of an externally supplied board (e.g. JSON from the UI). */
export function assertBoard(value: unknown): asserts value is Board {
  if (!Array.isArray(value) || value.length !== CELL_COUNT) {
    throw new PuzzleFormatError(`board must be an array of ${CELL_COUNT} numbers`);
  }
  for (const v of value) {
    if (!Number.isInteger(v) || v < 0 || v > 9) throw new PuzzleFormatError(`invalid cell value ${JSON.stringify(v)}`);
  }
}

/** Compact one-line form, using `.` for empty cells. */
export function toLine(board: Board): string {
  return board.map((v) => (v === 0 ? "." : String(v))).join("");
}

/** Multi-line grid with box separators, for terminals and logs. */
export function toGrid(board: Board): string {
  const lines: string[] = [];
  for (let r = 0; r < SIZE; r++) {
    if (r > 0 && r % 3 === 0) lines.push("------+-------+------");
    const row = board.slice(r * SIZE, r * SIZE + SIZE).map((v) => (v === 0 ? "." : String(v)));
    lines.push([row.slice(0, 3), row.slice(3, 6), row.slice(6, 9)].map((g) => g.join(" ")).join(" | "));
  }
  return lines.join("\n");
}

/**
 * Cells whose digit also appears in one of their peers. Returned sorted and
 * de-duplicated so the UI can highlight them directly.
 */
export function findConflicts(board: Board): number[] {
  const conflicts = new Set<number>();
  for (let cell = 0; cell < CELL_COUNT; cell++) {
    const v = board[cell];
    if (!v) continue;
    for (const peer of PEERS[cell] ?? []) {
      if (board[peer] === v) conflicts.add(cell);
    }
  }
  return [...conflicts].sort((a, b) => a - b);
}

export function countGivens(board: Board): number {
  return board.reduce((n, v) => n + (v === 0 ? 0 : 1), 0);
}

/** True when every cell is filled and no unit repeats a digit. */
export function isSolved(board: Board): boolean {
  return board.length === CELL_COUNT && board.every((v) => v >= 1 && v <= 9) && findConflicts(board).length === 0;
}

/** True when `solution` keeps every given of `puzzle`. */
export function respectsGivens(puzzle: Board, solution: Board): boolean {
  return puzzle.every((v, i) => v === 0 || solution[i] === v);
}
