/**
 * End-to-end tests with real sockets: the real FetchTransport talks to real
 * node:http receivers on 127.0.0.1, and the receiver verifies signatures.
 */
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { afterEach, describe, expect, it } from "vitest";
import { createApp } from "../src/app.js";
import { silentLogger } from "../src/logger.js";
import { verify } from "../src/signing.js";
import { FetchTransport } from "../src/transport.js";
import { testConfig } from "./helpers.js";

const servers: Server[] = [];

afterEach(async () => {
  await Promise.all(
    servers.splice(0).map((s) => {
      s.closeAllConnections();
      return new Promise((r) => s.close(r));
    }),
  );
});

async function receiver(
  handler: (req: IncomingMessage, body: string, res: ServerResponse) => void,
): Promise<string> {
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => handler(req, Buffer.concat(chunks).toString("utf8"), res));
  });
  servers.push(server);
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  return `http://127.0.0.1:${(server.address() as AddressInfo).port}/hook`;
}

const fastConfig = {
  ...testConfig,
  timeoutMs: 200,
  leaseMs: 1_000,
  backoff: { baseDelayMs: 1, maxDelayMs: 5, multiplier: 2 },
};

describe("end to end over real HTTP", () => {
  it("delivers signed webhooks that a receiver can verify, retrying 5xx", async () => {
    let secret = "";
    let calls = 0;
    const seen: string[] = [];
    const url = await receiver((req, body, res) => {
      calls += 1;
      try {
        verify(secret, req.headers, body);
      } catch {
        res.writeHead(401).end(); // fatal → dead letter → assertion below fails
        return;
      }
      seen.push(JSON.parse(body).id);
      res.writeHead(calls === 1 ? 502 : 204).end();
    });

    const { service, worker } = createApp(
      { host: "127.0.0.1", port: 0, delivery: fastConfig },
      { logger: silentLogger },
    );
    secret = (await service.createEndpoint({ url })).secret;
    const { deliveryIds } = await service.publish({ id: "evt_e2e", type: "user.signed_up", data: { u: 1 } });

    await waitForTerminal(worker, service, deliveryIds[0]!);
    const { delivery, attempts } = await service.getDelivery(deliveryIds[0]!);
    expect(delivery.status).toBe("succeeded");
    expect(attempts.map((a) => a.statusCode)).toEqual([502, 204]);
    expect(seen).toEqual(["evt_e2e", "evt_e2e"]);
  });

  it("records timeouts and refused connections as retryable network errors", async () => {
    const hanging = await receiver(() => {
      /* never respond */
    });
    const transport = new FetchTransport();

    const timeout = await transport.send({ url: hanging, headers: {}, body: "{}", timeoutMs: 50 });
    expect(timeout).toMatchObject({ kind: "network-error", timedOut: true });

    // Bind then close a server to obtain a port nothing is listening on.
    const closed = await receiver(() => undefined);
    await new Promise((r) => servers.pop()!.close(r));
    const refused = await transport.send({ url: closed, headers: {}, body: "{}", timeoutMs: 500 });
    expect(refused).toMatchObject({ kind: "network-error", timedOut: false });
    if (refused.kind === "network-error") expect(refused.message).toMatch(/ECONNREFUSED|fetch failed/);
  });

  it("does not follow redirects and truncates large response bodies", async () => {
    const redirecting = await receiver((_req, _body, res) => {
      res.writeHead(302, { location: "http://169.254.169.254/" }).end();
    });
    const chatty = await receiver((_req, _body, res) => {
      res.writeHead(500, { "retry-after": "7" }).end("e".repeat(10_000));
    });
    const transport = new FetchTransport();

    expect(await transport.send({ url: redirecting, headers: {}, body: "{}", timeoutMs: 500 })).toMatchObject({
      kind: "response",
      status: 302,
    });
    const result = await transport.send({ url: chatty, headers: {}, body: "{}", timeoutMs: 500 });
    expect(result).toMatchObject({ kind: "response", status: 500, retryAfter: "7" });
    if (result.kind === "response") expect(result.bodySnippet).toHaveLength(512);
  });
});

async function waitForTerminal(
  worker: { tick(): Promise<unknown> },
  service: { getDelivery(id: string): Promise<{ delivery: { status: string } }> },
  id: string,
): Promise<void> {
  for (let i = 0; i < 200; i++) {
    await worker.tick();
    const { status } = (await service.getDelivery(id)).delivery;
    if (status === "succeeded" || status === "dead") return;
    await new Promise((r) => setTimeout(r, 5));
  }
  throw new Error("delivery did not finish");
}
