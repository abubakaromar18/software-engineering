import { CELL_COUNT } from "../src/core/topology.js";

/** Builds a board from {cellIndex: digit}; all other cells empty. */
export function boardWith(givens: Record<number, number>): number[] {
  const board = new Array<number>(CELL_COUNT).fill(0);
  for (const [cell, digit] of Object.entries(givens)) board[Number(cell)] = digit;
  return board;
}

/** Cell index from 0-based row and column. */
export const at = (row: number, col: number): number => row * 9 + col;
