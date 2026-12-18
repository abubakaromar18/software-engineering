/** Runtime configuration, read once from the environment with safe defaults. */

export interface RetryConfig {
  /** Total attempts including the first one. */
  maxAttempts: number;
  /** Delay before the first retry; doubles on each subsequent retry. */
  baseDelayMs: number;
  /** Upper bound for a single delay. */
  maxDelayMs: number;
}

export interface AppConfig {
  databaseUrl: string;
  retry: RetryConfig;
}

function positiveInt(env: NodeJS.ProcessEnv, name: string, fallback: number): number {
  const raw = env[name];
  if (raw === undefined || raw === "") return fallback;
  const value = Number(raw);
  if (!Number.isInteger(value) || value < 0) {
    throw new Error(`${name} must be a non-negative integer, got "${raw}"`);
  }
  return value;
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): AppConfig {
  const maxAttempts = positiveInt(env, "RETRY_MAX_ATTEMPTS", 5);
  if (maxAttempts < 1) throw new Error("RETRY_MAX_ATTEMPTS must be at least 1");
  return {
    databaseUrl: env.DATABASE_URL ?? "file:./inventory.db",
    retry: {
      maxAttempts,
      baseDelayMs: positiveInt(env, "RETRY_BASE_DELAY_MS", 5),
      maxDelayMs: positiveInt(env, "RETRY_MAX_DELAY_MS", 100),
    },
  };
}
