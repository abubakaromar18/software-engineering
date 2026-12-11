/**
 * Time is injected everywhere so retry schedules and signature tolerance
 * windows can be tested deterministically without sleeping.
 */
export interface Clock {
  now(): Date;
}

export const systemClock: Clock = {
  now: () => new Date(),
};

/** A clock that only moves when told to. Used by tests and simulations. */
export class ManualClock implements Clock {
  private current: number;

  constructor(start: Date = new Date("2026-01-01T00:00:00Z")) {
    this.current = start.getTime();
  }

  now(): Date {
    return new Date(this.current);
  }

  advance(ms: number): void {
    if (ms < 0) throw new RangeError("ManualClock cannot move backwards");
    this.current += ms;
  }
}
