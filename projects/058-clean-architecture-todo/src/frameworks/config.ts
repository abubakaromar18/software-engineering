/**
 * Configuration is read once, at the edge, and passed inward as plain values.
 * Nothing deeper than this layer ever reads process.env.
 */
export interface AppConfig {
  readonly host: string;
  readonly port: number;
  /** Where todos are persisted; null keeps them in memory only. */
  readonly dataFile: string | null;
}

export const DEFAULT_DATA_FILE = "data/todos.json";

export function loadConfig(env: Readonly<Record<string, string | undefined>>): AppConfig {
  return {
    host: env["TODO_HOST"] ?? "127.0.0.1",
    port: parsePort(env["TODO_PORT"] ?? "3000"),
    dataFile: parseDataFile(env["TODO_DATA_FILE"]),
  };
}

function parsePort(raw: string): number {
  const port = Number(raw);
  if (!Number.isInteger(port) || port < 0 || port > 65_535) {
    throw new Error(`TODO_PORT must be an integer between 0 and 65535, got "${raw}"`);
  }
  return port;
}

/** `TODO_DATA_FILE=:memory:` opts out of persistence. */
function parseDataFile(raw: string | undefined): string | null {
  if (raw === ":memory:") {
    return null;
  }
  return raw === undefined || raw.trim() === "" ? DEFAULT_DATA_FILE : raw;
}
