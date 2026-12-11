/**
 * The HTTP boundary. The worker depends on the `Transport` interface, not on
 * fetch, so tests can script receiver behaviour (timeouts, 503s, resets)
 * without opening sockets.
 */

export interface TransportRequest {
  url: string;
  headers: Record<string, string>;
  body: string;
  timeoutMs: number;
}

export type TransportResult =
  | {
      kind: "response";
      status: number;
      retryAfter?: string;
      bodySnippet: string;
    }
  | {
      kind: "network-error";
      /** True when the attempt was aborted by our own timeout. */
      timedOut: boolean;
      message: string;
    };

export interface Transport {
  send(request: TransportRequest): Promise<TransportResult>;
}

const SNIPPET_BYTES = 512;

/** Production transport built on the global fetch API (Node 20+). */
export class FetchTransport implements Transport {
  async send(request: TransportRequest): Promise<TransportResult> {
    try {
      const response = await fetch(request.url, {
        method: "POST",
        headers: request.headers,
        body: request.body,
        // Redirects are NOT followed: a subscriber URL that redirects is
        // misconfigured, and following redirects is an SSRF foothold.
        redirect: "manual",
        signal: AbortSignal.timeout(request.timeoutMs),
      });
      const text = await readSnippet(response);
      const retryAfter = response.headers.get("retry-after");
      return {
        kind: "response",
        status: response.status,
        bodySnippet: text,
        ...(retryAfter !== null ? { retryAfter } : {}),
      };
    } catch (error) {
      const timedOut = error instanceof DOMException && error.name === "TimeoutError";
      return {
        kind: "network-error",
        timedOut,
        message: timedOut ? `timed out after ${request.timeoutMs}ms` : describe(error),
      };
    }
  }
}

/** Reads at most SNIPPET_BYTES of the body, then cancels the stream. */
async function readSnippet(response: Response): Promise<string> {
  if (!response.body) return "";
  const reader = response.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    while (total < SNIPPET_BYTES) {
      const { done, value } = await reader.read();
      if (done) break;
      chunks.push(value);
      total += value.byteLength;
    }
  } finally {
    await reader.cancel().catch(() => undefined);
  }
  return Buffer.concat(chunks).subarray(0, SNIPPET_BYTES).toString("utf8");
}

function describe(error: unknown): string {
  if (error instanceof Error) {
    // undici wraps the real socket error (ECONNREFUSED etc.) in `cause`.
    const cause = (error as Error & { cause?: unknown }).cause;
    return cause instanceof Error ? `${error.message}: ${cause.message}` : error.message;
  }
  return String(error);
}
