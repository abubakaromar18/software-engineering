/**
 * Candidate sets as 9-bit masks: bit (d - 1) set means digit d is still possible.
 *
 * A Uint16Array of 81 masks is the whole solver state, so cloning a search
 * node is one typed-array copy and set operations are single CPU instructions.
 */

/** Mask with all nine digits possible. */
export const ALL_DIGITS = 0x1ff;

/** The mask containing only digit `d` (1-9). */
export function bit(d: number): number {
  return 1 << (d - 1);
}

/** Number of digits in a mask (Kernighan's bit count; at most 9 iterations). */
export function popcount(mask: number): number {
  let count = 0;
  for (let m = mask; m !== 0; m &= m - 1) count++;
  return count;
}

/** True when exactly one digit remains. */
export function isSingle(mask: number): boolean {
  return mask !== 0 && (mask & (mask - 1)) === 0;
}

/** The digit of a single-digit mask. Callers must check `isSingle` first. */
export function soleDigit(mask: number): number {
  return 32 - Math.clz32(mask);
}

/** Digits in a mask, ascending. */
export function digitsOf(mask: number): number[] {
  const digits: number[] = [];
  for (let d = 1; d <= 9; d++) if (mask & bit(d)) digits.push(d);
  return digits;
}
