import type { RetryConfig } from "./config.js";
import { OptimisticLockError } from "./errors.js";

export type Sleep = (ms: number) => Promise<void>;

export const realSleep: Sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

export interface RetryOptions extends RetryConfig {
  sleep?: Sleep;
  /** Returns a value in [0, 1); injectable so tests are deterministic. */
  random?: () => number;
  /** Called before each retry; handy for metrics or logging. */
  onRetry?: (attempt: number, error: OptimisticLockError) => void;
}

/**
 * Re-runs a whole read-modify-write cycle when it loses an optimistic-lock
 * race. Only OptimisticLockError is retried: every other error is a real
 * answer (not found, not enough stock) and retrying would not change it.
 *
 * Delays use exponential backoff with "full jitter" so that writers that
 * collided once do not collide again in lock-step.
 */
export async function retryOnConflict<T>(
  operation: (attempt: number) => Promise<T>,
  options: RetryOptions,
): Promise<T> {
  const sleep = options.sleep ?? realSleep;
  const random = options.random ?? Math.random;

  for (let attempt = 1; ; attempt++) {
    try {
      return await operation(attempt);
    } catch (error) {
      if (!(error instanceof OptimisticLockError) || attempt >= options.maxAttempts) {
        throw error;
      }
      options.onRetry?.(attempt, error);
      const ceiling = Math.min(options.maxDelayMs, options.baseDelayMs * 2 ** (attempt - 1));
      await sleep(Math.floor(random() * ceiling));
    }
  }
}
