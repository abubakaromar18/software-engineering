/**
 * Configuration is read from the environment once, validated, and passed down
 * explicitly. Nothing else in the codebase touches process.env.
 */
import type { BackoffPolicy } from "./backoff.js";

export interface DeliveryConfig {
  /** Total attempts per delivery generation before it is dead-lettered. */
  maxAttempts: number;
  /** Per-attempt HTTP timeout. */
  timeoutMs: number;
  /** How long a claimed delivery is reserved for one worker. Must exceed timeoutMs. */
  leaseMs: number;
  /** Max deliveries attempted concurrently per worker tick. */
  batchSize: number;
  pollIntervalMs: number;
  backoff: BackoffPolicy;
  /** Disable an endpoint after this many dead-lettered deliveries in a row. 0 = never. */
  disableAfterConsecutiveFailures: number;
  /** Reject non-https endpoint URLs (should be true in production). */
  requireHttps: boolean;
}

export interface Config {
  host: string;
  port: number;
  /** Bearer token for the admin API. Unset = no auth (local development only). */
  adminToken?: string;
  delivery: DeliveryConfig;
}

export const defaultDeliveryConfig: DeliveryConfig = {
  maxAttempts: 8,
  timeoutMs: 10_000,
  leaseMs: 30_000,
  batchSize: 16,
  pollIntervalMs: 500,
  // 5s, 10s, 20s, ... capped at 1h → 8 attempts span roughly 10 minutes.
  backoff: { baseDelayMs: 5_000, maxDelayMs: 3_600_000, multiplier: 2 },
  disableAfterConsecutiveFailures: 5,
  requireHttps: false,
};

type Env = Record<string, string | undefined>;

export function loadConfig(env: Env = process.env): Config {
  const d = defaultDeliveryConfig;
  const delivery: DeliveryConfig = {
    maxAttempts: int(env, "WEBHOOK_MAX_ATTEMPTS", d.maxAttempts, 1),
    timeoutMs: int(env, "WEBHOOK_TIMEOUT_MS", d.timeoutMs, 1),
    leaseMs: int(env, "WEBHOOK_LEASE_MS", d.leaseMs, 1),
    batchSize: int(env, "WEBHOOK_BATCH_SIZE", d.batchSize, 1),
    pollIntervalMs: int(env, "WEBHOOK_POLL_INTERVAL_MS", d.pollIntervalMs, 10),
    backoff: {
      baseDelayMs: int(env, "WEBHOOK_BACKOFF_BASE_MS", d.backoff.baseDelayMs, 1),
      maxDelayMs: int(env, "WEBHOOK_BACKOFF_MAX_MS", d.backoff.maxDelayMs, 1),
      multiplier: d.backoff.multiplier,
    },
    disableAfterConsecutiveFailures: int(
      env,
      "WEBHOOK_DISABLE_AFTER_FAILURES",
      d.disableAfterConsecutiveFailures,
      0,
    ),
    requireHttps: bool(env, "WEBHOOK_REQUIRE_HTTPS", d.requireHttps),
  };
  validateDelivery(delivery);

  const adminToken = env.ADMIN_TOKEN?.trim();
  return {
    host: env.HOST ?? "127.0.0.1",
    port: int(env, "PORT", 3000, 0),
    ...(adminToken ? { adminToken } : {}),
    delivery,
  };
}

export function validateDelivery(c: DeliveryConfig): void {
  if (c.leaseMs <= c.timeoutMs) {
    // Otherwise a slow-but-alive attempt could be re-claimed by another worker.
    throw new Error("WEBHOOK_LEASE_MS must be greater than WEBHOOK_TIMEOUT_MS");
  }
  if (c.backoff.maxDelayMs < c.backoff.baseDelayMs) {
    throw new Error("WEBHOOK_BACKOFF_MAX_MS must be >= WEBHOOK_BACKOFF_BASE_MS");
  }
}

function int(env: Env, key: string, fallback: number, min: number): number {
  const raw = env[key];
  if (raw === undefined || raw === "") return fallback;
  const value = Number(raw);
  if (!Number.isInteger(value) || value < min) {
    throw new Error(`${key} must be an integer >= ${min}, got "${raw}"`);
  }
  return value;
}

function bool(env: Env, key: string, fallback: boolean): boolean {
  const raw = env[key];
  if (raw === undefined || raw === "") return fallback;
  if (raw === "true" || raw === "1") return true;
  if (raw === "false" || raw === "0") return false;
  throw new Error(`${key} must be true/false, got "${raw}"`);
}
