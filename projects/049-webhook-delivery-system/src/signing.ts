/**
 * Webhook signing and verification, following the Standard Webhooks scheme
 * (https://www.standardwebhooks.com):
 *
 *   webhook-id:        the event id (stable across retries → receivers dedupe on it)
 *   webhook-timestamp: unix seconds at the time of THIS attempt
 *   webhook-signature: space-separated list of "v1,<base64 HMAC-SHA256>"
 *
 * The signed content is `${id}.${timestamp}.${body}`. Including the timestamp
 * lets receivers reject replayed requests outside a tolerance window; including
 * the id binds the signature to the dedupe key.
 */
import { createHmac, randomBytes, timingSafeEqual } from "node:crypto";

const SECRET_PREFIX = "whsec_";
const SIGNATURE_VERSION = "v1";
const DEFAULT_TOLERANCE_SECONDS = 5 * 60;

export const HEADER_ID = "webhook-id";
export const HEADER_TIMESTAMP = "webhook-timestamp";
export const HEADER_SIGNATURE = "webhook-signature";

export interface SignatureHeaders {
  [HEADER_ID]: string;
  [HEADER_TIMESTAMP]: string;
  [HEADER_SIGNATURE]: string;
}

/** Generates a new random signing secret in the `whsec_<base64>` format. */
export function generateSecret(): string {
  return SECRET_PREFIX + randomBytes(24).toString("base64");
}

function secretKey(secret: string): Buffer {
  if (!secret.startsWith(SECRET_PREFIX)) {
    throw new Error(`Signing secret must start with "${SECRET_PREFIX}"`);
  }
  const key = Buffer.from(secret.slice(SECRET_PREFIX.length), "base64");
  if (key.length < 16) throw new Error("Signing secret is too short");
  return key;
}

function computeSignature(secret: string, id: string, timestamp: number, body: string): string {
  return createHmac("sha256", secretKey(secret))
    .update(`${id}.${timestamp}.${body}`)
    .digest("base64");
}

/**
 * Produces the headers for one attempt. Signs with every secret supplied so a
 * receiver holding either the old or the new secret can verify during rotation.
 */
export function sign(
  secrets: readonly string[],
  id: string,
  body: string,
  now: Date,
): SignatureHeaders {
  if (secrets.length === 0) throw new Error("At least one signing secret is required");
  const timestamp = Math.floor(now.getTime() / 1000);
  const signatures = secrets
    .map((s) => `${SIGNATURE_VERSION},${computeSignature(s, id, timestamp, body)}`)
    .join(" ");
  return {
    [HEADER_ID]: id,
    [HEADER_TIMESTAMP]: String(timestamp),
    [HEADER_SIGNATURE]: signatures,
  };
}

export class SignatureVerificationError extends Error {}

export interface VerifyOptions {
  now?: Date;
  toleranceSeconds?: number;
}

/**
 * Receiver-side verification. Exported so the demo receiver (and real
 * consumers) can use exactly the same algorithm the sender uses.
 *
 * Throws SignatureVerificationError; never returns false, so a forgotten
 * check of a boolean can't silently accept a forged request.
 */
export function verify(
  secret: string,
  headers: Record<string, string | string[] | undefined>,
  body: string,
  options: VerifyOptions = {},
): void {
  const id = single(headers[HEADER_ID]);
  const timestampRaw = single(headers[HEADER_TIMESTAMP]);
  const signatureHeader = single(headers[HEADER_SIGNATURE]);
  if (!id || !timestampRaw || !signatureHeader) {
    throw new SignatureVerificationError("Missing webhook signature headers");
  }

  const timestamp = Number(timestampRaw);
  if (!Number.isInteger(timestamp)) {
    throw new SignatureVerificationError("Invalid webhook timestamp");
  }
  const nowSeconds = Math.floor((options.now ?? new Date()).getTime() / 1000);
  const tolerance = options.toleranceSeconds ?? DEFAULT_TOLERANCE_SECONDS;
  if (Math.abs(nowSeconds - timestamp) > tolerance) {
    throw new SignatureVerificationError("Webhook timestamp outside tolerance window");
  }

  const expected = Buffer.from(computeSignature(secret, id, timestamp, body), "base64");
  const matched = signatureHeader.split(" ").some((part) => {
    const [version, value] = part.split(",", 2);
    if (version !== SIGNATURE_VERSION || !value) return false;
    const candidate = Buffer.from(value, "base64");
    // timingSafeEqual throws on length mismatch, so guard first.
    return candidate.length === expected.length && timingSafeEqual(candidate, expected);
  });
  if (!matched) throw new SignatureVerificationError("No matching webhook signature");
}

function single(value: string | string[] | undefined): string | undefined {
  return Array.isArray(value) ? value[0] : value;
}
