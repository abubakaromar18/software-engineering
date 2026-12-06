/**
 * Runtime configuration, read once from environment variables and validated.
 * Everything else receives a typed `Config` object, so no module reads
 * `process.env` directly and tests can build any configuration they need.
 */
export interface Config {
  /** TCP port for the HTTP server. */
  readonly port: number;
  /** When false, DataLoaders run with batching and caching off: the classic N+1. */
  readonly batching: boolean;
  /** Maximum selection-set depth accepted by the validation phase. */
  readonly maxQueryDepth: number;
  /** Simulated round-trip time per data-store call, to make N+1 visible in timings. */
  readonly dbLatencyMs: number;
  /** Largest page size `albums(first:)` accepts. */
  readonly maxPageSize: number;
  /** Add `extensions.dbQueries` (count and statements) to every response. */
  readonly exposeQueryStats: boolean;
}

export const defaultConfig: Config = {
  port: 4000,
  batching: true,
  maxQueryDepth: 8,
  dbLatencyMs: 0,
  maxPageSize: 50,
  exposeQueryStats: true,
};

type Env = Readonly<Record<string, string | undefined>>;

export function loadConfig(env: Env = process.env): Config {
  return {
    port: readInt(env, "PORT", defaultConfig.port, 1, 65_535),
    batching: readBool(env, "DATALOADER_BATCHING", defaultConfig.batching),
    maxQueryDepth: readInt(env, "MAX_QUERY_DEPTH", defaultConfig.maxQueryDepth, 1, 100),
    dbLatencyMs: readInt(env, "DB_LATENCY_MS", defaultConfig.dbLatencyMs, 0, 10_000),
    maxPageSize: readInt(env, "MAX_PAGE_SIZE", defaultConfig.maxPageSize, 1, 1_000),
    exposeQueryStats: readBool(env, "EXPOSE_QUERY_STATS", defaultConfig.exposeQueryStats),
  };
}

function readInt(env: Env, name: string, fallback: number, min: number, max: number): number {
  const raw = env[name];
  if (raw === undefined || raw.trim() === "") return fallback;
  const value = Number(raw);
  if (!Number.isInteger(value) || value < min || value > max) {
    throw new Error(`${name} must be an integer between ${min} and ${max}, got "${raw}"`);
  }
  return value;
}

function readBool(env: Env, name: string, fallback: boolean): boolean {
  const raw = env[name]?.trim().toLowerCase();
  if (raw === undefined || raw === "") return fallback;
  if (["1", "true", "yes", "on"].includes(raw)) return true;
  if (["0", "false", "no", "off"].includes(raw)) return false;
  throw new Error(`${name} must be a boolean (true/false), got "${env[name]}"`);
}
