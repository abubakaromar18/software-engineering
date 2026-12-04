export interface ServerConfig {
  readonly host: string;
  readonly port: number;
  /** Directory with index.html and styles.css. */
  readonly publicDir: string;
  /** Compiled JavaScript (tsc output), served under /js/. */
  readonly scriptDir: string;
}

export const DEFAULT_CONFIG: ServerConfig = {
  host: "127.0.0.1",
  port: 8042,
  publicDir: "public",
  scriptDir: "dist",
};

/** Reads HOST / PORT / PUBLIC_DIR / SCRIPT_DIR; `env` is a parameter so this stays pure. */
export function loadConfig(env: Readonly<Record<string, string | undefined>>): ServerConfig {
  const rawPort = env["PORT"];
  let port = DEFAULT_CONFIG.port;
  if (rawPort !== undefined && rawPort !== "") {
    port = Number(rawPort);
    if (!Number.isInteger(port) || port < 0 || port > 65_535) {
      throw new Error(`PORT must be an integer in [0, 65535], got "${rawPort}"`);
    }
  }
  return {
    host: env["HOST"] || DEFAULT_CONFIG.host,
    port,
    publicDir: env["PUBLIC_DIR"] || DEFAULT_CONFIG.publicDir,
    scriptDir: env["SCRIPT_DIR"] || DEFAULT_CONFIG.scriptDir,
  };
}
