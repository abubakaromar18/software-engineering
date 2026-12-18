import { describe, expect, it } from "vitest";
import { loadConfig } from "../src/config.js";

describe("loadConfig", () => {
  it("uses defaults when nothing is set", () => {
    expect(loadConfig({})).toEqual({
      databaseUrl: "file:./inventory.db",
      retry: { maxAttempts: 5, baseDelayMs: 5, maxDelayMs: 100 },
    });
  });

  it("reads overrides from the environment", () => {
    const config = loadConfig({ DATABASE_URL: "file:/tmp/x.db", RETRY_MAX_ATTEMPTS: "9", RETRY_BASE_DELAY_MS: "0" });
    expect(config.databaseUrl).toBe("file:/tmp/x.db");
    expect(config.retry).toMatchObject({ maxAttempts: 9, baseDelayMs: 0 });
  });

  it("rejects malformed numbers", () => {
    expect(() => loadConfig({ RETRY_MAX_ATTEMPTS: "lots" })).toThrow(/non-negative integer/);
    expect(() => loadConfig({ RETRY_MAX_ATTEMPTS: "0" })).toThrow(/at least 1/);
  });
});
