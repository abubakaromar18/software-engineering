import { describe, expect, it } from "vitest";
import { defaultConfig, loadConfig } from "../src/config.js";

describe("loadConfig", () => {
  it("uses defaults when nothing is set", () => {
    expect(loadConfig({})).toEqual(defaultConfig);
  });

  it("parses integers and booleans", () => {
    const config = loadConfig({
      PORT: "8080",
      DATALOADER_BATCHING: "off",
      MAX_QUERY_DEPTH: "5",
      DB_LATENCY_MS: "20",
      EXPOSE_QUERY_STATS: "false",
    });
    expect(config).toMatchObject({
      port: 8080,
      batching: false,
      maxQueryDepth: 5,
      dbLatencyMs: 20,
      exposeQueryStats: false,
    });
  });

  it.each([
    ["PORT", "0"],
    ["PORT", "http"],
    ["MAX_QUERY_DEPTH", "2.5"],
    ["DB_LATENCY_MS", "-1"],
    ["DATALOADER_BATCHING", "maybe"],
  ])("rejects invalid %s=%s", (name, value) => {
    expect(() => loadConfig({ [name]: value })).toThrow(name);
  });
});
