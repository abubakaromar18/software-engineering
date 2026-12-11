/**
 * End-to-end demo on localhost only. Starts two receivers that verify
 * signatures with the same `verify()` a real consumer would use:
 *
 *   - "flaky":  answers 503 (with Retry-After: 0) twice, then 200
 *   - "broken": always answers 500 until we "deploy a fix", then 200
 *
 * It publishes events, lets the worker retry with (shortened) exponential
 * backoff, shows the broken receiver's deliveries landing in the dead-letter
 * list, then fixes the receiver and replays them.
 */
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { createApp } from "./app.js";
import { loadConfig } from "./config.js";
import { silentLogger } from "./logger.js";
import { verify } from "./signing.js";

interface Receiver {
  server: Server;
  url: string;
  received: string[];
  setSecret(secret: string): void;
}

function startReceiver(name: string, respond: (n: number) => number): Promise<Receiver> {
  let secret = "";
  let requestCount = 0;
  const received: string[] = [];
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      const body = Buffer.concat(chunks).toString("utf8");
      try {
        verify(secret, req.headers, body);
      } catch (error) {
        console.log(`  [${name}] rejected: ${(error as Error).message}`);
        res.writeHead(401).end();
        return;
      }
      requestCount += 1;
      const status = respond(requestCount);
      const eventId = String(req.headers["webhook-id"]);
      console.log(`  [${name}] request #${requestCount} for ${eventId} → ${status}`);
      if (status === 200) received.push(eventId);
      res.writeHead(status, status === 503 ? { "retry-after": "0" } : {}).end();
    });
  });
  return new Promise((resolve) => {
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address() as AddressInfo;
      resolve({
        server,
        url: `http://127.0.0.1:${port}/webhooks`,
        received,
        setSecret: (s) => (secret = s),
      });
    });
  });
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function waitUntil(predicate: () => Promise<boolean>, timeoutMs = 10_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (!(await predicate())) {
    if (Date.now() > deadline) throw new Error("demo timed out");
    await sleep(25);
  }
}

async function main(): Promise<void> {
  const config = loadConfig({
    WEBHOOK_MAX_ATTEMPTS: "4",
    WEBHOOK_BACKOFF_BASE_MS: "50",
    WEBHOOK_BACKOFF_MAX_MS: "400",
    WEBHOOK_POLL_INTERVAL_MS: "20",
    WEBHOOK_TIMEOUT_MS: "2000",
    WEBHOOK_LEASE_MS: "5000",
  });
  const { service, worker } = createApp(config, { logger: silentLogger });

  let brokenIsFixed = false;
  const flaky = await startReceiver("flaky", (n) => (n <= 2 ? 503 : 200));
  const broken = await startReceiver("broken", () => (brokenIsFixed ? 200 : 500));

  const a = await service.createEndpoint({ url: flaky.url, eventTypes: ["order.created"] });
  const b = await service.createEndpoint({ url: broken.url, eventTypes: ["*"] });
  flaky.setSecret(a.secret);
  broken.setSecret(b.secret);

  console.log("1) Publishing order.created (fans out to both endpoints)");
  const published = await service.publish({ id: "evt_order_1001", type: "order.created", data: { orderId: 1001, total: 42.5 } });
  console.log(`   deliveries: ${published.deliveryIds.length}`);
  const again = await service.publish({ id: "evt_order_1001", type: "order.created", data: {} });
  console.log(`   re-publishing the same id is idempotent: created=${again.created}`);

  worker.start();
  await waitUntil(async () => {
    const all = await service.listDeliveries();
    return all.every((d) => d.status === "succeeded" || d.status === "dead");
  });

  console.log("\n2) After retries:");
  for (const d of await service.listDeliveries()) {
    const { attempts } = await service.getDelivery(d.id);
    const trail = attempts.map((t) => t.statusCode ?? t.error).join(" → ");
    console.log(`   ${d.endpointId === a.endpoint.id ? "flaky " : "broken"}  ${d.status.padEnd(9)} attempts: ${trail}`);
  }
  console.log(`   dead letters: ${(await service.listDeadLetters()).length}`);

  console.log("\n3) Fixing the broken receiver and replaying its dead letters");
  brokenIsFixed = true;
  await service.replayAllForEndpoint(b.endpoint.id);
  await waitUntil(async () =>
    (await service.listDeliveries()).every((d) => d.status === "succeeded"),
  );
  console.log(`   broken receiver now has: ${broken.received.join(", ")}`);
  console.log(`   dead letters: ${(await service.listDeadLetters()).length}`);

  await worker.stop();
  flaky.server.close();
  broken.server.close();
}

main().catch((error: unknown) => {
  console.error(error);
  process.exit(1);
});
