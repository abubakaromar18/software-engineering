/**
 * Maps an HTTP attempt result to a retry decision. Kept as a pure function so
 * the policy is explicit, documented in one place and exhaustively testable.
 */
import type { AttemptOutcome } from "./domain.js";
import type { TransportResult } from "./transport.js";

export interface Classification {
  outcome: AttemptOutcome;
  /** Human-readable reason recorded on the attempt / delivery. */
  reason: string;
  /** True when the receiver told us the endpoint is permanently gone. */
  endpointGone: boolean;
}

/** 4xx codes that indicate a transient condition and are worth retrying. */
const RETRYABLE_CLIENT_ERRORS = new Set([408, 409, 425, 429]);

export function classify(result: TransportResult): Classification {
  if (result.kind === "network-error") {
    // Connection refused, DNS failure, reset, timeout: all plausibly transient.
    return { outcome: "retryable", reason: result.message, endpointGone: false };
  }

  const { status } = result;
  if (status >= 200 && status < 300) {
    return { outcome: "success", reason: `HTTP ${status}`, endpointGone: false };
  }
  if (status === 410) {
    // 410 Gone is the conventional "unsubscribe me" signal.
    return { outcome: "fatal", reason: "HTTP 410 Gone", endpointGone: true };
  }
  if (status >= 500 || RETRYABLE_CLIENT_ERRORS.has(status)) {
    return { outcome: "retryable", reason: `HTTP ${status}`, endpointGone: false };
  }
  // 3xx (we never follow redirects) and remaining 4xx: the request itself is
  // wrong (bad URL, auth, payload rejected). Retrying the same bytes won't help.
  return { outcome: "fatal", reason: `HTTP ${status}`, endpointGone: false };
}
