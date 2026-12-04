/**
 * Well-known benchmark puzzles, as 81-character lines.
 * Sources: Peter Norvig's "Solving Every Sudoku Puzzle" essay and the
 * widely circulated puzzles from Arto Inkala; `hard` is Inkala's 2012 "world's hardest" puzzle.
 */
export const SAMPLE_PUZZLES = {
  easy: "003020600900305001001806400008102900700000008006708200002609500800203009005010300",
  medium: "4.....8.5.3..........7......2.....6.....8.4......1.......6.3.7.5..2.....1.4......",
  hard: "8..........36......7..9.2...5...7.......457.....1...3...1....68..85...1..9....4..",
  /** A minimal (17-clue) puzzle: the fewest givens a uniquely solvable Sudoku can have. */
  minimal: "...8.1..........435............7.8........1...2..3....6......75..34........2..6..",
} as const satisfies Record<string, string>;

export type SampleName = keyof typeof SAMPLE_PUZZLES;
