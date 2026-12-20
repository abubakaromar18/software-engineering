import { ValidationError } from "./errors.js";

export const TITLE_MAX_LENGTH = 200;

/**
 * Value object for a todo's title.
 *
 * Construction is the only place the rules are checked, so any `Title` that
 * exists is valid by definition and the rest of the code never re-validates.
 */
export class Title {
  private constructor(readonly value: string) {}

  static of(raw: string): Title {
    // Collapse runs of whitespace so "  buy   milk " and "buy milk" are the same title.
    const normalised = raw.trim().replace(/\s+/g, " ");
    if (normalised.length === 0) {
      throw new ValidationError("Title must not be empty");
    }
    if (normalised.length > TITLE_MAX_LENGTH) {
      throw new ValidationError(`Title must be at most ${TITLE_MAX_LENGTH} characters`);
    }
    return new Title(normalised);
  }

  equals(other: Title): boolean {
    return this.value === other.value;
  }

  toString(): string {
    return this.value;
  }
}
