import type { AddressInfo } from "node:net";
import { afterEach, describe, expect, it } from "vitest";
import { type App, createApp } from "../src/app.js";
import { ManualClock } from "../src/clock.js";
import { silentLogger } from "../src/logger.js";
import { ScriptedTransport, http, ok, testConfig } from "./helpers.js";

let app: App | undefined;

async function start(adminToken?: string) {
  const transport = new ScriptedTransport();
  app = createApp(
    { host: "127.0.0.1", port: 0, delivery: testConfig, ...(adminToken ? { adminToken } : {}) },
    { transport, clock: new ManualClock(), logger: silentLogger, random: () => 1 },
  );
  await new Promise<void>((resolve) => app!.server.listen(0, "127.0.0.1", resolve));
  const { port } = app.server.address() as AddressInfo;
  const base = `http://127.0.0.1:${port}`;

  const call = async (method: string, path: string, body?: unknown, headers: Record<string, string> = {}) => {
    const res = await fetch(base + path, {
      method,
      headers: { ...(body !== undefined ? { "content-type": "application/json" } : {}), ...headers },
      ...(body !== undefined ? { body: typeof body === "string" ? body : JSON.stringify(body) } : {}),
    });
    const text = await res.text();
    return { status: res.status, body: text ? JSON.parse(text) : undefined };
  };
  return { app, transport, call };
}

afterEach(async () => {
  if (app) await new Promise((resolve) => app!.server.close(resolve));
  app = undefined;
});

describe("admin API", () => {
  it("runs the full publish → fail → dead-letter → replay flow over HTTP", async () => {
    const { app, transport, call } = await start();

    const created = await call("POST", "/endpoints", { url: "https://a.test/hook", eventTypes: ["order.created"] });
    expect(created.status).toBe(201);
    expect(created.body.secret).toMatch(/^whsec_/);
    const endpointId: string = created.body.id;

    const listed = await call("GET", "/endpoints");
    expect(listed.body).toHaveLength(1);
    expect(listed.body[0]).not.toHaveProperty("secret");
    expect(listed.body[0]).not.toHaveProperty("secrets");

    const published = await call("POST", "/events", { id: "evt_42", type: "order.created", data: { n: 42 } });
    expect(published).toEqual({
      status: 202,
      body: { eventId: "evt_42", created: true, deliveryIds: [expect.any(String)] },
    });
    const repeat = await call("POST", "/events", { id: "evt_42", type: "order.created" });
    expect(repeat.status).toBe(200);
    expect(repeat.body.created).toBe(false);

    transport.script("https://a.test/hook", http(422));
    await app.worker.tick();

    const deliveryId: string = published.body.deliveryIds[0];
    const dead = await call("GET", "/dead-letters");
    expect(dead.body.map((d: { id: string }) => d.id)).toEqual([deliveryId]);
    expect((await call("GET", "/deliveries?status=dead")).body).toHaveLength(1);

    const detail = await call("GET", `/deliveries/${deliveryId}`);
    expect(detail.body.delivery.status).toBe("dead");
    expect(detail.body.attempts[0]).toMatchObject({ statusCode: 422, outcome: "fatal" });

    transport.script("https://a.test/hook", ok());
    expect((await call("POST", `/deliveries/${deliveryId}/replay`)).status).toBe(202);
    await app.worker.tick();
    expect((await call("GET", `/deliveries/${deliveryId}`)).body.delivery.status).toBe("succeeded");

    // Replaying a delivery that isn't dead is a conflict.
    expect((await call("POST", `/deliveries/${deliveryId}/replay`)).status).toBe(409);

    const rotated = await call("POST", `/endpoints/${endpointId}/rotate-secret`);
    expect(rotated.body.secret).toMatch(/^whsec_/);
    expect((await call("POST", `/endpoints/${endpointId}/enable`)).body.enabled).toBe(true);
    expect((await call("POST", `/endpoints/${endpointId}/replay-dead-letters`)).body).toEqual({ replayed: [] });
  });

  it("maps errors to JSON responses with proper status codes", async () => {
    const { call } = await start();
    expect(await call("GET", "/nope")).toMatchObject({ status: 404, body: { error: "NotFoundError" } });
    expect(await call("DELETE", "/endpoints")).toMatchObject({ status: 405 });
    expect(await call("GET", "/endpoints/ep_missing")).toMatchObject({ status: 404 });
    expect(await call("POST", "/endpoints", "{not json")).toMatchObject({ status: 400 });
    expect(await call("POST", "/endpoints", [1, 2])).toMatchObject({ status: 400 });
    expect(await call("POST", "/endpoints", { url: "ftp://x" })).toMatchObject({ status: 400 });
    expect(await call("GET", "/deliveries?status=lost")).toMatchObject({ status: 400 });
    expect(
      await call("POST", "/events", "x=1", { "content-type": "application/x-www-form-urlencoded" }),
    ).toMatchObject({ status: 400, body: { message: expect.stringMatching(/Content-Type/) } });
  });

  it("rejects oversized bodies", async () => {
    const { call } = await start();
    const huge = { type: "a", data: "x".repeat(1024 * 1024 + 1) };
    expect((await call("POST", "/events", huge)).status).toBe(413);
  });

  it("requires a bearer token when configured, except for /health", async () => {
    const { call } = await start("t0ken");
    expect((await call("GET", "/health")).status).toBe(200);
    expect((await call("GET", "/endpoints")).status).toBe(401);
    expect((await call("GET", "/endpoints", undefined, { authorization: "Bearer wrong" })).status).toBe(401);
    expect((await call("GET", "/endpoints", undefined, { authorization: "Bearer t0ken" })).status).toBe(200);
  });
});
