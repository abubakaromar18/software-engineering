# 048 · Idempotency Keys

**Stack:** Java 21 (records, sealed interfaces, pattern-matching `switch`), Spring Boot 3.3, JUnit 5 · **Level:** Intermediate · **Area:** API design

A payment endpoint you can safely retry. Clients send an `Idempotency-Key` header with
`POST /payments`. The first request charges the card and stores the exact HTTP response. Every
retry with the same key gets that stored response back, byte for byte, and the card is never
charged twice. This is the same contract Stripe, Adyen and PayPal expose.

```text
POST /payments  Idempotency-Key: 3f1c…  {"amount":1999,…}   →  201 Created            (charged)
POST /payments  Idempotency-Key: 3f1c…  {"amount":1999,…}   →  201 Created            (replayed, not charged)
                                                                Idempotent-Replayed: true
POST /payments  Idempotency-Key: 3f1c…  {"amount":250000,…} →  422 key reused for a different request
```

## Why this matters

Networks fail *after* the server did the work. The client sees a timeout and cannot know whether
the payment happened. Without a key it has to choose between retrying, which risks a double
charge, and giving up, which risks a lost sale. The key turns "retry" into "tell me what happened
the first time, or do it now if it never happened". `RetryScenariosTest` plays out each failure
case end to end and checks how many times money moved:

| Scenario | Without a key | With a key |
|---|---|---|
| Response lost on the way back to the client | 2 charges | 1 charge, original response replayed |
| Processor timeout (503), client retries | 1 charge | 1 charge; the 503 is not cached, so the retry really runs |
| Server crashes after charging, before storing the response | 2 charges | 1 charge, because the key is forwarded to the processor, which de-duplicates too |
| Two retries race each other | 2 charges | 1 charge; the loser gets `409` + `Retry-After` |

## Request lifecycle

```mermaid
stateDiagram-v2
    [*] --> Claim: request arrives (body already validated)
    Claim --> Execute: key free, expired, or abandoned (lease ran out)
    Claim --> Compare: key already held

    Compare --> R422: fingerprint differs → 422 key reused
    Compare --> R409: same fingerprint, IN_PROGRESS → 409 + Retry-After
    Compare --> Replay: same fingerprint, COMPLETED → stored response + Idempotent-Replayed

    Execute --> Complete: 2xx / 4xx (a definite answer)
    Execute --> Release: 5xx or exception (outcome unknown)
    Complete --> [*]: record COMPLETED, response stored
    Release --> [*]: record deleted, next retry executes again
```

## Architecture

```text
 web/ (Spring MVC)                      idempotency/ (plain Java)            payment/ (plain Java)
 ┌──────────────────────┐  execute(key,  ┌──────────────────────┐            ┌────────────────────┐
 │ PaymentController    │  fingerprint,  │ IdempotencyService   │  operation │ PaymentService     │
 │  • validates body    │──operation)───▶│  claim → run →       │───────────▶│  pay(cmd, key) ────┼──▶ PaymentGateway
 │  • builds ScopedKey  │                │  complete | release  │            │                    │    (Simulated…; de-dupes
 │  • maps outcome→HTTP │◀─ Outcome ─────│                      │            │  PaymentRepository │     on the same key)
 │ RequestFingerprinter │  (sealed)      │ IdempotencyStore     │            └────────────────────┘
 │ ApiExceptionHandler  │                │  └ InMemory… (CHM)   │
 └──────────────────────┘                └──────────────────────┘
 config/: PaymentsConfiguration (composition root) · IdempotencyProperties · ExpiredKeyPurger (@Scheduled)
```

The `idempotency` and `payment` packages import nothing from Spring. All wiring sits in one
`@Configuration` class, which is why the core runs and is tested without a framework (see
`run-tests.sh`).

## Concepts and design decisions

**Atomic claim with a unique key.** The whole scheme depends on one operation: of N concurrent
requests with the same key, exactly one may win the right to execute. `InMemoryIdempotencyStore`
gets this from `ConcurrentHashMap.compute`, which runs atomically per key. A database gets it
from a unique index plus `INSERT … ON CONFLICT DO NOTHING`, and Redis from `SET key val NX PX`.
The `IdempotencyStore` port is written around that one guarantee, so swapping the adapter does not
touch the algorithm. `manySimultaneousRetriesExecuteExactlyOnce` fires 32 threads at one key and
checks that the operation runs once.

**Scoped keys.** Keys are namespaced by client (`ScopedKey`). Two merchants who both send
`order-1` must never see each other's responses. In production the scope comes from the
authenticated principal; here the `X-Client-Id` header stands in for it.

**Request fingerprinting.** A SHA-256 of the operation name plus the *parsed and re-serialised*
body is stored with the key. Reusing a key with a different body returns `422` instead of quietly
replaying a response to a different question. Hashing the parsed record rather than the raw bytes
means a client that reorders JSON keys or changes whitespace on retry is still recognised as the
same request (tested in `retryWithReorderedJsonIsStillTheSameRequest`).

**What gets cached.** 2xx and 4xx are definite answers: a decline (`402`) is replayed exactly like
a success, so a retry cannot turn a decline into a charge. 5xx and exceptions mean the outcome is
unknown, so the key is *released* and the next retry gets a real attempt. Request validation runs
*before* the key is claimed, so a malformed body never burns a key: the client can fix it and
retry with the same key.

**Concurrent duplicates fail fast.** A retry that arrives while the first request is still running
gets `409 Conflict` with `Retry-After`, instead of blocking a server thread on an unknown wait.
This is the same choice Stripe makes.

**Leases and fencing tokens.** An `IN_PROGRESS` record holds a lease (`lock-lease`, 30 s). If the
owner dies, the key becomes claimable once the lease runs out, so it is never stuck. Each claim
carries a random token, and `complete`/`release` only succeed for the current token. A slow
original that wakes up after a takeover cannot overwrite the new owner's result
(`abandonedClaimCanBeTakenOverAfterItsLease`).

**End-to-end idempotency.** Local bookkeeping alone cannot cover a crash between "processor
charged" and "response stored". The key is therefore forwarded to the `PaymentGateway`, and
`SimulatedPaymentGateway` de-duplicates on it, as real processors do. The retry turns into a
lookup on the processor side (`serverCrashAfterChargingButBeforeStoringTheResponse`).

**Sealed outcomes.** `IdempotencyOutcome` is a sealed interface (`Executed`, `Replayed`,
`InProgress`, `KeyReused`), and the controller handles it with an exhaustive `switch`. A fifth
outcome added later would be a compile error until every caller handles it.

**Testability.** Time comes from an injected `Clock`, so expiry and lease tests move a
`MutableClock` forward instead of sleeping. The processor is an in-process simulator with
injectable failures, so the service runs with no network and no credentials.

### Trade-offs

- **The in-memory store is single-node.** It is correct for one instance only. Behind a load
  balancer, two instances would each accept the same key. A shared store (Postgres/Redis) is
  required for horizontal scaling; the port is shaped for exactly that.
- **Retention is a contract.** After 24 h a key is forgotten and the same key starts a new
  payment. A longer retention is safer but costs storage. Clients must not retry for longer than
  the retention window.
- **The lease must outlast the slowest real execution.** If it is too short, a slow request and a
  takeover can both execute. Fencing stops the second write, and processor-side idempotency stops
  the double charge, but the work still runs twice.
- **Replay after a takeover can create a second local `Payment` row.** The processor returns the
  original charge, but `PaymentService` records a new payment id for it. A production version
  would look up an existing payment by `chargeId` first, or derive the payment id from the key.
- **Storing full responses** makes replays exact and cheap, but responses must not contain
  anything that should not be persisted. Here they hold only payment metadata, never card data.

## API

| Method & path | Headers | Responses |
|---|---|---|
| `POST /payments` | `Idempotency-Key` (required, ≤ 255 chars of `A-Za-z0-9._:-`), `X-Client-Id` (required) | `201` created · `402` declined · `400` invalid body or key · `409` same key in flight · `422` key reused · `503` processor down (not cached) |
| `GET /payments/{id}` | | `200` · `404` |

Errors are RFC 9457 `application/problem+json` with stable `type` URNs such as
`urn:problem:idempotency-key-reused`.

Test card tokens: `tok_declined` is declined, `tok_unavailable` makes the processor unavailable,
and anything else is approved.

## Build, run, test

Requires JDK 21 and Maven 3.9+.

```bash
mvn test              # everything: core unit tests + Spring MockMvc API tests
mvn spring-boot:run   # starts on http://localhost:8080
./run-tests.sh        # core + payment tests only, no Maven (needs the junit5 package's jars)
```

Configuration (`application.yml`, or environment variables such as `IDEMPOTENCY_LOCK_LEASE=10s`):

```yaml
idempotency:
  retention: 24h            # how long a key is remembered
  lock-lease: 30s           # how long an in-flight request may hold a key
  purge-interval-ms: 300000 # background clean-up of expired records
```

> **Test status in the build environment.** Maven Central was not reachable where this project
> was generated, so `mvn test` could not run there. The 53 framework-independent tests
> (`idempotency`, `payment`, including the 32-thread concurrency test and the end-to-end retry
> scenarios) were run with `./run-tests.sh` and all pass. The Spring layer (`web/`, `config/`)
> and `PaymentApiTest` are written against Spring Boot 3.3 and run with `mvn test` on any machine
> with Maven Central access.

## Example session

```bash
KEY=$(uuidgen)
pay() { curl -s -i localhost:8080/payments -H 'Content-Type: application/json' \
          -H "Idempotency-Key: $KEY" -H 'X-Client-Id: shop-42' -d "$1"; }

pay '{"amount":1999,"currency":"USD","source":"tok_visa","description":"Coffee"}'
# HTTP/1.1 201
# Location: /payments/pay_5b0e…
# {"id":"pay_5b0e…","amount":1999,"currency":"USD","status":"succeeded","chargeId":"ch_000001","createdAt":"2026-12-10T18:40:12.481Z"}

pay '{"amount":1999,"currency":"USD","source":"tok_visa","description":"Coffee"}'
# HTTP/1.1 201
# Location: /payments/pay_5b0e…
# Idempotent-Replayed: true
# {"id":"pay_5b0e…", … identical body …}

pay '{"amount":250000,"currency":"USD","source":"tok_visa","description":"Coffee"}'
# HTTP/1.1 422
# {"type":"urn:problem:idempotency-key-reused","title":"Idempotency-Key reused","status":422,
#  "detail":"This Idempotency-Key was already used with a different request. Use a new key for a new payment.", …}
```

## Project layout

```text
src/main/java/dev/omar/payments/
  idempotency/   IdempotencyService, IdempotencyStore (+ InMemory), IdempotencyRecord,
                 IdempotencyOutcome, IdempotencyKey, ScopedKey, RequestFingerprint, StoredResponse, IdempotencyPolicy
  payment/       PaymentService, ChargeCommand, Payment, PaymentGateway (+ Simulated), PaymentRepository (+ InMemory)
  web/           PaymentController, PaymentRequest/Response, RequestFingerprinter, ApiExceptionHandler
  config/        PaymentsConfiguration, IdempotencyProperties, ExpiredKeyPurger
src/test/java/dev/omar/payments/
  idempotency/   store semantics, service state machine, 32-thread race, leases and fencing
  payment/       service, simulated gateway, RetryScenariosTest (the failure stories, end to end)
  web/           PaymentApiTest (MockMvc, full HTTP contract)
```

## Possible extensions

- `JdbcIdempotencyStore` on Postgres (`PRIMARY KEY (scope, key)`, `ON CONFLICT DO NOTHING`) and a
  `RedisIdempotencyStore` (`SET NX PX` + Lua for compare-and-set), sharing one contract test suite.
- A generic `@Idempotent` annotation plus servlet filter that captures any handler's response, so
  every unsafe endpoint gets the behaviour without controller code.
- Record the payment and the idempotency response in the same database transaction (or use an
  outbox), which closes the crash window without relying on the processor.
- Metrics: replay rate, 409 rate and lease takeovers are useful signals of client retry storms.
