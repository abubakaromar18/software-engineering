import { describe, expect, it } from "vitest";
import {
  HEADER_SIGNATURE,
  SignatureVerificationError,
  generateSecret,
  sign,
  verify,
} from "../src/signing.js";

const now = new Date("2026-06-01T12:00:00Z");
const body = JSON.stringify({ id: "evt_1", type: "order.created", data: { total: 10 } });

describe("signing", () => {
  it("generates distinct whsec_ secrets", () => {
    const a = generateSecret();
    expect(a).toMatch(/^whsec_[A-Za-z0-9+/=]{32}$/);
    expect(generateSecret()).not.toBe(a);
  });

  it("produces headers that verify with the same secret", () => {
    const secret = generateSecret();
    const headers = sign([secret], "evt_1", body, now);
    expect(headers["webhook-id"]).toBe("evt_1");
    expect(headers["webhook-timestamp"]).toBe(String(now.getTime() / 1000));
    expect(headers[HEADER_SIGNATURE]).toMatch(/^v1,/);
    expect(() => verify(secret, { ...headers }, body, { now })).not.toThrow();
  });

  it("is deterministic for a fixed secret, id, timestamp and body", () => {
    const secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw";
    expect(sign([secret], "msg", "{}", now)).toEqual(sign([secret], "msg", "{}", now));
  });

  it("rejects a tampered body", () => {
    const secret = generateSecret();
    const headers = sign([secret], "evt_1", body, now);
    expect(() => verify(secret, { ...headers }, body.replace("10", "1000"), { now })).toThrow(
      SignatureVerificationError,
    );
  });

  it("rejects a signature moved onto a different event id", () => {
    const secret = generateSecret();
    const headers = { ...sign([secret], "evt_1", body, now), "webhook-id": "evt_2" };
    expect(() => verify(secret, headers, body, { now })).toThrow(/No matching/);
  });

  it("rejects the wrong secret", () => {
    const headers = sign([generateSecret()], "evt_1", body, now);
    expect(() => verify(generateSecret(), { ...headers }, body, { now })).toThrow(/No matching/);
  });

  it("rejects timestamps outside the tolerance window (replay protection)", () => {
    const secret = generateSecret();
    const headers = sign([secret], "evt_1", body, now);
    const later = new Date(now.getTime() + 6 * 60 * 1000);
    expect(() => verify(secret, { ...headers }, body, { now: later })).toThrow(/tolerance/);
    expect(() =>
      verify(secret, { ...headers }, body, { now: later, toleranceSeconds: 600 }),
    ).not.toThrow();
  });

  it("signs with every active secret so both sides of a rotation verify", () => {
    const oldSecret = generateSecret();
    const newSecret = generateSecret();
    const headers = sign([newSecret, oldSecret], "evt_1", body, now);
    expect(headers[HEADER_SIGNATURE].split(" ")).toHaveLength(2);
    expect(() => verify(oldSecret, { ...headers }, body, { now })).not.toThrow();
    expect(() => verify(newSecret, { ...headers }, body, { now })).not.toThrow();
  });

  it("rejects missing headers, bad timestamps and unknown versions", () => {
    const secret = generateSecret();
    const headers = sign([secret], "evt_1", body, now);
    expect(() => verify(secret, {}, body, { now })).toThrow(/Missing/);
    expect(() => verify(secret, { ...headers, "webhook-timestamp": "abc" }, body, { now })).toThrow(
      /Invalid webhook timestamp/,
    );
    const v2 = headers[HEADER_SIGNATURE].replace("v1,", "v2,");
    expect(() => verify(secret, { ...headers, [HEADER_SIGNATURE]: v2 }, body, { now })).toThrow(
      /No matching/,
    );
  });

  it("refuses malformed secrets and empty secret lists", () => {
    expect(() => sign([], "evt_1", body, now)).toThrow(/At least one/);
    expect(() => sign(["not-a-secret"], "evt_1", body, now)).toThrow(/whsec_/);
    expect(() => sign(["whsec_c2hvcnQ="], "evt_1", body, now)).toThrow(/too short/);
  });
});
