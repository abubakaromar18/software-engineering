/**
 * Retry scheduling: capped exponential backoff with "equal jitter".
 *
 *   ceiling(n) = min(maxDelay, baseDelay * multiplier^(n-1))
 *   delay(n)   = ceiling(n)/2 + random() * ceiling(n)/2
 *
 * Why jitter: when a receiver goes down, every delivery to it fails at once.
 * Without jitter they would all retry at the same instants and hammer it the
 * moment it recovers (a "thundering herd"). Equal jitter spreads retries
 * while still guaranteeing the delay grows — full jitter (random() * ceiling)
 * can pick ~0 and retry immediately, which is unfriendly to a sick receiver.
 */
export interface BackoffPolicy {
  baseDelayMs: number;
  maxDelayMs: number;
  multiplier: number;
}

export type RandomSource = () => number;

export function backoffCeiling(policy: BackoffPolicy, attemptNumber: number): number {
  if (!Number.isInteger(attemptNumber) || attemptNumber < 1) {
    throw new RangeError("attemptNumber must be a positive integer");
  }
  const exponential = policy.baseDelayMs * policy.multiplier ** (attemptNumber - 1);
  return Math.min(policy.maxDelayMs, exponential);
}

/** Delay to wait after the given (1-based) failed attempt. */
export function backoffDelay(
  policy: BackoffPolicy,
  attemptNumber: number,
  random: RandomSource = Math.random,
): number {
  const ceiling = backoffCeiling(policy, attemptNumber);
  const half = ceiling / 2;
  return Math.round(half + random() * half);
}

/**
 * Parses a Retry-After header (delta-seconds or an HTTP date) into
 * milliseconds from `now`. Returns undefined for absent or malformed values.
 */
export function parseRetryAfter(value: string | null | undefined, now: Date): number | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  if (/^\d+$/.test(trimmed)) return Number(trimmed) * 1000;
  const date = Date.parse(trimmed);
  if (Number.isNaN(date)) return undefined;
  return Math.max(0, date - now.getTime());
}
