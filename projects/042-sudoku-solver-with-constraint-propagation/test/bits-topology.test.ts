import { describe, expect, it } from "vitest";
import { ALL_DIGITS, bit, digitsOf, isSingle, popcount, soleDigit } from "../src/core/bits.js";
import { boxOf, cellName, PEERS, UNITS, UNITS_OF } from "../src/core/topology.js";

describe("bit masks", () => {
  it("maps digits to bits and back", () => {
    for (let d = 1; d <= 9; d++) {
      expect(isSingle(bit(d))).toBe(true);
      expect(soleDigit(bit(d))).toBe(d);
    }
  });

  it("counts and lists digits", () => {
    expect(popcount(ALL_DIGITS)).toBe(9);
    expect(popcount(0)).toBe(0);
    expect(digitsOf(bit(2) | bit(7) | bit(9))).toEqual([2, 7, 9]);
    expect(isSingle(0)).toBe(false);
    expect(isSingle(bit(1) | bit(2))).toBe(false);
  });
});

describe("grid topology", () => {
  it("has 27 units of 9 distinct cells", () => {
    expect(UNITS).toHaveLength(27);
    for (const unit of UNITS) expect(new Set(unit).size).toBe(9);
  });

  it("gives every cell 3 units and 20 peers, never itself", () => {
    UNITS_OF.forEach((units, cell) => {
      expect(units).toHaveLength(3);
      expect(PEERS[cell]).toHaveLength(20);
      expect(PEERS[cell]).not.toContain(cell);
    });
  });

  it("numbers boxes left-to-right, top-to-bottom", () => {
    expect(boxOf(0)).toBe(0);
    expect(boxOf(8)).toBe(2);
    expect(boxOf(40)).toBe(4);
    expect(boxOf(80)).toBe(8);
  });

  it("names cells in r/c notation", () => {
    expect(cellName(0)).toBe("r1c1");
    expect(cellName(80)).toBe("r9c9");
  });
});
