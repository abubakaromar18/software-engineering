import { describe, expect, it } from "vitest";
import { backoffCeiling, backoffDelay, parseRetryAfter } from "../src/backoff.js";
import { classify } from "../src/classify.js";
import { defaultDeliveryConfig, loadConfig } from "../src/config.js";
import { http, ok, refused } from "./helpers.js";

const policy = { baseDelayMs: 1_000, maxDelayMs: 30_000, multiplier: 2 };

describe("backoff", () => {
  it("grows exponentially and caps at maxDelay", () => {
    expect([1, 2, 3, 4, 5, 6, 7].map((n) => backoffCeiling(policy, n))).toEqual([
      1_000, 2_000, 4_000, 8_000, 16_000, 30_000, 30_000,
    ]);
  });

  it("applies equal jitter: delay is always within [ceiling/2, ceiling]", () => {
    expect(backoffDelay(policy, 3, () => 0)).toBe(2_000);
    expect(backoffDelay(policy, 3, () => 1)).toBe(4_000);
    for (let i = 0; i < 200; i++) {
      const d = backoffDelay(policy, 4);
      expect(d).toBeGreaterThanOrEqual(4_000);
      expect(d).toBeLessThanOrEqual(8_000);
    }
  });

  it("rejects invalid attempt numbers", () => {
    expect(() => backoffCeiling(policy, 0)).toThrow(RangeError);
    expect(() => backoffCeiling(policy, 1.5)).toThrow(RangeError);
  });

  it("parses Retry-After as seconds or an HTTP date", () => {
    const now = new Date("2026-06-01T12:00:00Z");
    expect(parseRetryAfter("120", now)).toBe(120_000);
    expect(parseRetryAfter("Mon, 01 Jun 2026 12:00:30 GMT", now)).toBe(30_000);
    expect(parseRetryAfter("Mon, 01 Jun 2026 11:00:00 GMT", now)).toBe(0);
    expect(parseRetryAfter("soon", now)).toBeUndefined();
    expect(parseRetryAfter(undefined, now)).toBeUndefined();
  });
});

describe("classify", () => {
  it.each([200, 201, 204, 299])("treats %i as success", (status) => {
    expect(classify(ok(status)).outcome).toBe("success");
  });

  it.each([500, 502, 503, 504, 408, 409, 425, 429])("retries %i", (status) => {
    expect(classify(http(status)).outcome).toBe("retryable");
  });

  it.each([301, 302, 400, 401, 403, 404, 413, 422])("gives up on %i", (status) => {
    expect(classify(http(status)).outcome).toBe("fatal");
  });

  it("treats 410 Gone as fatal and as an unsubscribe signal", () => {
    expect(classify(http(410))).toEqual({ outcome: "fatal", reason: "HTTP 410 Gone", endpointGone: true });
  });

  it("retries network errors and timeouts", () => {
    expect(classify(refused).outcome).toBe("retryable");
    expect(
      classify({ kind: "network-error", timedOut: true, message: "timed out" }).outcome,
    ).toBe("retryable");
  });
});

describe("config", () => {
  it("uses defaults for an empty environment", () => {
    const config = loadConfig({});
    expect(config.delivery).toEqual(defaultDeliveryConfig);
    expect(config.port).toBe(3000);
    expect(config.adminToken).toBeUndefined();
  });

  it("reads overrides", () => {
    const config = loadConfig({
      PORT: "8080",
      ADMIN_TOKEN: " s3cret ",
      WEBHOOK_MAX_ATTEMPTS: "3",
      WEBHOOK_REQUIRE_HTTPS: "true",
    });
    expect(config.port).toBe(8080);
    expect(config.adminToken).toBe("s3cret");
    expect(config.delivery.maxAttempts).toBe(3);
    expect(config.delivery.requireHttps).toBe(true);
  });

  it("fails fast on invalid values", () => {
    expect(() => loadConfig({ WEBHOOK_MAX_ATTEMPTS: "0" })).toThrow(/>= 1/);
    expect(() => loadConfig({ WEBHOOK_TIMEOUT_MS: "abc" })).toThrow(/integer/);
    expect(() => loadConfig({ WEBHOOK_REQUIRE_HTTPS: "yes" })).toThrow(/true\/false/);
    expect(() => loadConfig({ WEBHOOK_TIMEOUT_MS: "40000" })).toThrow(/LEASE_MS must be greater/);
    expect(() =>
      loadConfig({ WEBHOOK_BACKOFF_BASE_MS: "10000", WEBHOOK_BACKOFF_MAX_MS: "100" }),
    ).toThrow(/BACKOFF_MAX_MS/);
  });
});
