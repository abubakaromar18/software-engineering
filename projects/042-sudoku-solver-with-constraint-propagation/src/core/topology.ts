/**
 * The fixed geometry of a 9x9 grid, computed once at module load.
 *
 * Cells are numbered 0..80 in row-major order. A *unit* is a row, column or
 * 3x3 box (27 in total); a cell's *peers* are the 20 other cells that share
 * at least one unit with it and therefore may not hold the same digit.
 */

export const SIZE = 9;
export const CELL_COUNT = SIZE * SIZE;

export const rowOf = (cell: number): number => Math.floor(cell / SIZE);
export const colOf = (cell: number): number => cell % SIZE;
export const boxOf = (cell: number): number => Math.floor(rowOf(cell) / 3) * 3 + Math.floor(colOf(cell) / 3);

const range = (n: number): number[] => Array.from({ length: n }, (_, i) => i);
const ALL_CELLS = range(CELL_COUNT);

/** All 27 units: rows 0-8, then columns 0-8, then boxes 0-8. */
export const UNITS: readonly (readonly number[])[] = [
  ...range(SIZE).map((r) => ALL_CELLS.filter((c) => rowOf(c) === r)),
  ...range(SIZE).map((k) => ALL_CELLS.filter((c) => colOf(c) === k)),
  ...range(SIZE).map((b) => ALL_CELLS.filter((c) => boxOf(c) === b)),
];

/** For each cell, the three units (row, column, box) that contain it. */
export const UNITS_OF: readonly (readonly (readonly number[])[])[] = ALL_CELLS.map((c) =>
  UNITS.filter((unit) => unit.includes(c)),
);

/** For each cell, its 20 peers in ascending order. */
export const PEERS: readonly (readonly number[])[] = ALL_CELLS.map((c) => {
  const peers = new Set<number>();
  for (const unit of UNITS_OF[c] ?? []) for (const other of unit) if (other !== c) peers.add(other);
  return [...peers].sort((a, b) => a - b);
});

/** Human-friendly coordinate, e.g. cell 0 -> "r1c1", cell 80 -> "r9c9". */
export function cellName(cell: number): string {
  return `r${rowOf(cell) + 1}c${colOf(cell) + 1}`;
}
