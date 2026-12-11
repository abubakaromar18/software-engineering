# 049 · Webhook Delivery System

A webhook sender written in TypeScript on Node.js. It signs every request with HMAC-SHA256, retries failures with capped exponential backoff and jitter, honours `Retry-After`, keeps deliveries that run out of retries in a **dead-letter list**, and lets an operator **replay** them after the receiver is fixed. Webhook providers such as Stripe, GitHub and Svix run on this design.

The only runtime dependencies are Node built-ins (`node:http`, `node:crypto`, global `fetch`). The development dependencies are TypeScript and Vitest.

```
$ npm run demo
1) Publishing order.created (fans out to both endpoints)
   deliveries: 2
   re-publishing the same id is idempotent: created=false
  [flaky] request #1 for evt_order_1001 → 503
  [broken] request #1 for evt_order_1001 → 500
  [broken] request #2 for evt_order_1001 → 500
  [flaky] request #2 for evt_order_1001 → 503
  [flaky] request #3 for evt_order_1001 → 200
  [broken] request #3 for evt_order_1001 → 500
  [broken] request #4 for evt_order_1001 → 500

2) After retries:
   flaky   succeeded attempts: 503 → 503 → 200
   broken  dead      attempts: 500 → 500 → 500 → 500
   dead letters: 1

3) Fixing the broken receiver and replaying its dead letters
  [broken] request #5 for evt_order_1001 → 200
   broken receiver now has: evt_order_1001
   dead letters: 0
```

The demo talks only to receivers it starts itself on `127.0.0.1`. Each receiver checks signatures with the same `verify()` function a real consumer would use.

## Concepts demonstrated

| Concept | Where |
|---|---|
| HMAC request signing with replay protection and secret rotation | `src/signing.ts` |
| Exponential backoff with equal jitter, `Retry-After` parsing | `src/backoff.ts` |
| Explicit retry policy as a pure function (2xx / retryable / fatal / 410 Gone) | `src/classify.ts` |
| Delivery state machine, leases, at-least-once delivery | `src/domain.ts`, `src/worker.ts` |
| Dead-letter list, single and bulk replay, idempotent publish | `src/service.ts` |
| Endpoint-level circuit breaker (auto-disable after N dead letters) | `src/worker.ts` |
| Ports and adapters: `Store`, `Transport`, `Clock` interfaces | `src/store.ts`, `src/transport.ts`, `src/clock.ts` |
| Composition root and dependency injection | `src/app.ts` |
| Configuration validated at startup; typed errors mapped to HTTP status codes | `src/config.ts`, `src/errors.ts` |
| Graceful shutdown that drains in-flight work | `src/main.ts`, `DeliveryWorker.stop()` |
| Deterministic tests of time-based behaviour, without sleeps | `ManualClock`, `test/worker.test.ts` |

## Architecture

```mermaid
flowchart LR
    P[Producer] -- POST /events --> API[Admin API<br/>node:http + Router]
    O[Operator] -- dead letters / replay --> API
    API --> S[WebhookService]
    S -- event + 1 delivery per endpoint --> DB[(Store)]
    W[DeliveryWorker] -- claimDue lease --> DB
    W -- sign + POST --> T[Transport / fetch]
    T --> R1[Receiver A]
    T --> R2[Receiver B]
    W -- attempt log, next state --> DB
```

A single **event** fans out into one **delivery** for each subscribed endpoint. Each delivery has its own retry state:

```
pending ──claim──▶ in_flight ──2xx──────────────────────────▶ succeeded
   ▲                  │
   └──retryable───────┤ (attempts < max; wait = max(backoff, Retry-After) ≤ cap)
                      └──fatal / attempts exhausted──▶ dead ──replay──▶ pending
```

### Wire format (Standard Webhooks)

```
POST /hook HTTP/1.1
content-type: application/json
webhook-id: evt_order_1001                       ← stable across retries: dedupe on it
webhook-timestamp: 1767225600                    ← time of THIS attempt
webhook-signature: v1,K7n...= v1,9fQ...=         ← one per active secret

{"id":"evt_order_1001","type":"order.created","createdAt":"…","data":{…}}
```

The signature is `base64(HMAC-SHA256(key, "${id}.${timestamp}.${body}"))`. Receivers should reject requests whose timestamp is more than 5 minutes old, compare signatures in constant time, and accept the request if **any** of the listed signatures matches.

## Design decisions and trade-offs

- **At-least-once delivery, not exactly-once.** A worker can crash after the receiver returns 200 but before the success is saved. When its lease expires, the delivery is attempted again. Exactly-once delivery is impossible across a network boundary, so the system makes duplicates easy to handle: `webhook-id` stays the same on every retry and receivers dedupe on it. The trade-off is that receivers must be idempotent.
- **Leases instead of locks.** `claimDue` marks deliveries `in_flight` until `leaseExpiresAt`. Work owned by a worker that died comes back automatically, with no coordinator. The config rejects `leaseMs <= timeoutMs`, because a slow attempt could otherwise be claimed a second time while it is still running.
- **Equal jitter rather than full jitter.** Full jitter (`random × ceiling`) can pick a delay near zero and hit a struggling receiver again at once. Equal jitter (`ceiling/2 + random × ceiling/2`) still spreads retries out, which prevents a thundering herd, and guarantees the delay grows.
- **`Retry-After` is honoured only when it asks for a longer wait, and only up to `maxDelayMs`.** A receiver can slow us down, but it can't hold a delivery indefinitely.
- **Explicit classification.** 5xx, 408, 409, 425, 429, timeouts and connection errors are retried. Other 4xx responses and 3xx redirects are fatal, because sending the same bytes again won't help. 410 Gone also disables the endpoint. All of this lives in one pure function with a table-driven test.
- **Redirects are never followed.** A subscriber URL that redirects is misconfigured, and following redirects lets an attacker steer requests to internal addresses (SSRF). The e2e tests include a redirect to `169.254.169.254` to check this.
- **Circuit breaker for each endpoint.** After `WEBHOOK_DISABLE_AFTER_FAILURES` dead letters in a row, the endpoint is disabled and new events stop fanning out to it. After a fix, an operator calls `/enable` and then `/replay-dead-letters`. One success resets the count.
- **Secret rotation with two active secrets.** Rotating keeps the previous secret, and every request is signed with both. Receivers can then deploy the new secret whenever they're ready. A third rotation drops the oldest secret.
- **Secrets are shown once.** `POST /endpoints` returns the secret. List and get responses never include it.
- **Idempotent publish.** A producer can send its own event `id`. Publishing the same id again returns the original deliveries, and publishing it with a different type returns 409. This makes the producer→sender hop safe to retry.
- **Async `Store` interface around an in-memory adapter.** The interface is shaped for a database: `claimDue` maps to `UPDATE … WHERE status='pending' AND next_attempt_at <= now() … FOR UPDATE SKIP LOCKED`. The in-memory store clones values going in and out, so tests can't pass because of shared object references that a real database wouldn't have. *Trade-off:* the in-memory store is lost on restart. A Postgres adapter would be the first production change.
- **Fan-out is not transactional with the event insert.** In this in-memory version that's harmless. With a database, the event row and its delivery rows should be written in one transaction (a transactional outbox).
- **No framework.** The small hand-written router shows what frameworks do for you: routing, JSON body limits, error mapping and 405 handling. A larger API should use Fastify or similar.

## Admin API

| Method & path | Purpose |
|---|---|
| `GET /health` | Liveness (no auth) |
| `POST /endpoints` `{url, eventTypes?}` | Register a subscriber → returns `secret` once |
| `GET /endpoints`, `GET /endpoints/:id` | Inspect (secrets omitted) |
| `POST /endpoints/:id/rotate-secret` | New secret; previous stays valid |
| `POST /endpoints/:id/enable` | Re-enable after circuit breaker / 410 |
| `POST /endpoints/:id/replay-dead-letters` | Bulk replay after an outage |
| `POST /events` `{id?, type, data}` | Publish → `202` (or `200` on idempotent repeat) |
| `GET /deliveries?status=&endpointId=&eventId=` | Query deliveries |
| `GET /deliveries/:id` | Delivery and full attempt history |
| `POST /deliveries/:id/replay` | Replay one dead letter |
| `GET /dead-letters?endpointId=` | The dead-letter list |

If `ADMIN_TOKEN` is set, every route except `/health` requires `Authorization: Bearer <token>`. The token is compared in constant time.

## Build, run, test

Requires Node 20 or later.

```bash
npm install
npm test            # 83 tests: unit, service, worker, HTTP API, real-socket e2e
npm run coverage    # ~98% line coverage
npm run typecheck
npm run demo        # the walkthrough shown above
npm start           # API + worker on http://127.0.0.1:3000
```

Example session against `npm start`:

```bash
curl -s localhost:3000/endpoints -H 'content-type: application/json' \
  -d '{"url":"http://127.0.0.1:9000/hook","eventTypes":["order.created"]}'
curl -s localhost:3000/events -H 'content-type: application/json' \
  -d '{"id":"order-1","type":"order.created","data":{"total":42}}'
curl -s 'localhost:3000/dead-letters'
curl -s -X POST localhost:3000/deliveries/<deliveryId>/replay
```

### Configuration

| Variable | Default | Meaning |
|---|---|---|
| `HOST` / `PORT` | `127.0.0.1` / `3000` | API bind address |
| `ADMIN_TOKEN` | unset | Bearer token for the API (unset = no auth, local dev only) |
| `WEBHOOK_MAX_ATTEMPTS` | `8` | Attempts before dead-lettering |
| `WEBHOOK_TIMEOUT_MS` | `10000` | Per-attempt HTTP timeout |
| `WEBHOOK_LEASE_MS` | `30000` | Claim lease; must exceed timeout |
| `WEBHOOK_BATCH_SIZE` | `16` | Concurrent attempts per tick |
| `WEBHOOK_POLL_INTERVAL_MS` | `500` | Idle poll interval |
| `WEBHOOK_BACKOFF_BASE_MS` / `_MAX_MS` | `5000` / `3600000` | Backoff base and cap |
| `WEBHOOK_DISABLE_AFTER_FAILURES` | `5` | Circuit-breaker threshold (0 = off) |
| `WEBHOOK_REQUIRE_HTTPS` | `false` | Reject `http://` endpoint URLs |

## Testing approach

- **Time is injected.** `ManualClock` and a fixed random source (`() => 1`) make backoff schedules exact. Tests assert "next attempt in exactly 1000 ms, then 2000 ms" and never sleep.
- **Scripted transport.** `ScriptedTransport` plays back sequences like `503 → ECONNREFUSED → 200` for each URL, so the worker's state machine is tested without sockets.
- **Fault injection.** A test makes `appendAttempt` throw partway through processing and checks that the delivery is recovered only after its lease expires.
- **Real sockets where it matters.** The e2e tests run `FetchTransport` against real `node:http` receivers. They cover timeouts, refused connections, redirects that must not be followed, response-body truncation, and a receiver that verifies signatures.

## Possible extensions

- A Postgres `Store` using `FOR UPDATE SKIP LOCKED`, plus a transactional outbox for publishing.
- SSRF hardening: resolve DNS and reject private, loopback and link-local addresses in production.
- Per-endpoint rate limiting and concurrency caps, so one slow receiver can't starve the others.
- Ordered delivery per endpoint (FIFO with head-of-line blocking) as an opt-in mode.
- Metrics (attempt latency histogram, dead-letter gauge) and OpenTelemetry trace propagation.
- Retention of attempt history, and a small dashboard for dead letters.
