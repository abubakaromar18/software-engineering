import { TODO_FILTERS, type TodoFilter } from "../../application/index.js";
import { BadRequestError } from "./http.js";

/**
 * Parsing of raw, untrusted input shared by every controller (HTTP and CLI).
 * This is transport-level validation (is it a string? is it a date?), as
 * opposed to business validation, which the domain does.
 */

const DAY_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

/** Parse a `YYYY-MM-DD` calendar day into a UTC-midnight Date. */
export function parseDay(raw: string): Date {
  const match = DAY_PATTERN.exec(raw);
  if (match === null) {
    throw new BadRequestError(`Expected a date as YYYY-MM-DD, got "${raw}"`);
  }
  const [year, month, day] = [Number(match[1]), Number(match[2]), Number(match[3])];
  const date = new Date(Date.UTC(year, month - 1, day));
  // Date.UTC silently rolls 2026-02-30 over to March; reject that instead.
  if (date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) {
    throw new BadRequestError(`"${raw}" is not a real calendar date`);
  }
  return date;
}

export function parseFilter(raw: string | undefined): TodoFilter {
  if (raw === undefined) {
    return "all";
  }
  if ((TODO_FILTERS as readonly string[]).includes(raw)) {
    return raw as TodoFilter;
  }
  throw new BadRequestError(`Unknown filter "${raw}"; expected one of ${TODO_FILTERS.join(", ")}`);
}

export function asObject(body: unknown): Record<string, unknown> {
  if (typeof body !== "object" || body === null || Array.isArray(body)) {
    throw new BadRequestError("Request body must be a JSON object");
  }
  return body as Record<string, unknown>;
}

export function requireString(fields: Record<string, unknown>, name: string): string {
  const value = fields[name];
  if (typeof value !== "string") {
    throw new BadRequestError(`Field "${name}" must be a string`);
  }
  return value;
}

export function optionalDay(fields: Record<string, unknown>, name: string): Date | null {
  const value = fields[name];
  if (value === undefined || value === null) {
    return null;
  }
  if (typeof value !== "string") {
    throw new BadRequestError(`Field "${name}" must be a YYYY-MM-DD string or null`);
  }
  return parseDay(value);
}
