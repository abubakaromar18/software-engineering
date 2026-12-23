# DDD Bounded Contexts: Ordering and Shipping

Two **bounded contexts** from Domain-Driven Design, built in plain Python 3.12 with no runtime
dependencies. They model the same real-world "order" in two different ways and work together only
through versioned integration events.

- **Ordering** owns the commercial side: customers, SKUs, `Money`, order lines and the order lifecycle.
- **Shipping** owns the physical side: weights, parcels, courier addresses, carriers and tracking.

Neither context imports the other. Each one has its own aggregates, domain events, persistence and
outbox. Each one also has an **anti-corruption layer (ACL)** that translates the other side's
*published language* into its own commands. A second ACL keeps a deliberately awkward legacy carrier
API ("Acme Freight": pipe-delimited strings, pounds, error codes) out of the Shipping model.

## Context map

```mermaid
flowchart LR
    subgraph Ordering["Ordering context (upstream)"]
        OA[Order aggregate] --> OE[domain events]
        OE --> OC[contracts.py<br/>published language v1]
        OC --> OO[(outbox)]
        OACL[ACL: shipping_translator] --> OS[OrderingService]
        OS --> OA
    end

    subgraph Shipping["Shipping context (downstream)"]
        SACL[ACL: ordering_translator] --> SS[ShippingService]
        SS --> SA[Shipment aggregate]
        SA --> SE[domain events] --> SC[contracts.py] --> SO[(outbox)]
        SS --> CA[ACL: AcmeFreightAdapter]
        CAT[(parcel-spec catalog)] --> SACL
    end

    OO -- "ordering.order_placed.v1<br/>ordering.order_cancelled.v1" --> BUS{{message bus}}
    SO -- "shipping.shipment_dispatched.v1<br/>shipping.shipment_delivered.v1" --> BUS
    BUS --> SACL
    BUS --> OACL
    CA <--> ACME[[Acme Freight legacy API]]
    ACME -- "webhooks PU / DLV / EXC" --> CA
```

The composition root (`bootstrap.py`) is the only module that knows both contexts exist, and it only
connects them to the bus.

## Layout

```
src/ddd_contexts/
├── shared_kernel/domain.py      AggregateRoot, DomainEvent, DomainError. Nothing business-specific
├── platform/                    technical plumbing shared by both contexts
│   ├── messaging.py             Message envelope (JSON only), in-memory bus, payload validation
│   ├── outbox.py                transactional outbox, ordered relay, idempotent inbox, dead letters
│   └── persistence.py           aggregate store (deep-copy isolation), unit of work, optimistic locking
├── ordering/
│   ├── domain/                  Order aggregate, Money, Sku, DeliveryAddress, events
│   ├── application/             OrderingService (use cases) and the subscriber for Shipping events
│   ├── acl/shipping_translator  Shipping's messages -> MarkOrderShipped / MarkOrderDelivered
│   └── contracts.py             what Ordering publishes, versioned
├── shipping/
│   ├── domain/                  Shipment aggregate, Weight, Address, Item, Parcel, pack()
│   ├── application/             ShippingService, ports (CarrierGateway, ParcelSpecCatalog), subscriber
│   ├── acl/ordering_translator  Ordering's messages -> ScheduleShipment / CancelShipment
│   ├── acl/carrier_adapter      CarrierGateway implemented over the Acme legacy API
│   ├── infrastructure/catalog   parcel-spec catalogue adapter
│   └── contracts.py             what Shipping publishes, versioned
├── external/acme_freight.py     fake third-party carrier, so nothing touches a network
├── bootstrap.py                 composition root and message pump
└── __main__.py                  scripted demo
```

## Concepts demonstrated

| Concept | Where | Notes |
|---|---|---|
| Bounded contexts with their own ubiquitous language | `ordering/`, `shipping/` | "order_id" in Ordering is "order_ref" in Shipping. Ordering has `DeliveryAddress` with a free-text street; Shipping has `Address` with 1–3 courier lines. Prices never cross the boundary. |
| Aggregates and invariants | `Order`, `Shipment` | Every state change goes through the root, which enforces rules such as one price per SKU, no edits after placing, and no cancelling after dispatch. |
| Value objects | `Money`, `Sku`, `Weight`, `Address`, `Parcel` | Immutable and self-validating. `Money` uses `Decimal`, so `0.10 + 0.20 == 0.30`. |
| Domain events vs integration events | `*/domain/events.py` vs `*/contracts.py` | Domain events are internal and can change freely. Only some are mapped to versioned, JSON-only integration messages. A draft's cancellation is never published, for example. |
| Anti-corruption layers | `*/acl/` | Consumers parse the *documented schema*, not the producer's classes, and reject unknown versions. The carrier ACL converts grams to pounds (rounded up), escapes `|`, truncates fields to 35 characters, and maps scan codes and error codes to domain exceptions. |
| Transactional outbox | `platform/persistence.py`, `platform/outbox.py` | The aggregate and its outgoing messages are committed together. The relay publishes in order and stops at the first failure, so a cancel can never overtake its placement. |
| Idempotent consumers | `Inbox` | At-least-once delivery plus deduplication by message id. Redelivered `order_placed` messages create no second shipment or carrier booking. |
| Poison messages / dead-lettering | subscribers | Untranslatable messages (unknown SKU, an item too heavy for any parcel) are parked and the queue keeps moving. Transient failures are retried. |
| Eventual consistency and business conflicts | `ShippingEventsSubscriber.conflicts` | If a customer cancels while the parcel is already on the truck, both contexts stay internally consistent and the conflict is recorded for a person (refund or return) instead of crashing or retrying forever. |
| Remote calls outside transactions + compensation | `ShippingService._try_book` | Save intent, call the carrier, save the outcome. If the shipment changed meanwhile, the booking is voided. A carrier outage leaves the shipment `requested` for `book_pending()` to retry. |
| Optimistic concurrency | `InMemoryUnitOfWork.commit` | Versions are checked before any write, and a stale writer gets `ConcurrencyConflict`. |
| Ports and adapters | `shipping/application/ports.py` | `CarrierGateway` and `ParcelSpecCatalog` are written in Shipping's language. Replacing Acme means writing one new adapter. |
| Architecture fitness functions | `tests/test_architecture.py` | `ast`-based tests fail the build if a context imports the other, if domain code imports application or infrastructure code, or if anything except the composition root touches `external/`. |
| Bin packing | `shipping/domain/model.py::pack` | First-fit decreasing splits heavy orders into parcels under the configured weight limit. |

## Design decisions and trade-offs

- **Consumers own their schemas.** Shipping's ACL contains its own copy of the message-type names
  and field names instead of importing `ordering.contracts`. This duplicates a few string constants,
  but it means the contexts could live in separate repositories or services tomorrow. The
  architecture tests guarantee the separation.
- **Upstream/downstream, not shared database.** Ordering is upstream: it publishes and does not
  care who listens. Shipping protects itself with an ACL rather than conforming to Ordering's model.
  The cost is translation code, and the benefit is that either model can change independently.
- **Weights belong to Shipping.** Ordering does not know what a kettle weighs. Shipping looks
  weights up in its own parcel-spec catalogue during translation. An unknown SKU is therefore a
  poison message, which is the honest outcome: someone has to add the spec.
- **Small shared kernel.** Only `AggregateRoot`, `DomainEvent` and `DomainError` are shared. The
  `platform` package is technical (bus, outbox, store) and is forbidden by test from importing any
  business code.
- **Synchronous in-memory bus.** It keeps the demo and tests deterministic. The bus still sends
  every message through JSON so nothing but data crosses the boundary. A real system would swap in
  Kafka or RabbitMQ behind the same `publish` / `subscribe` shape, with the relay as a background
  worker.
- **Dead-lettering on `DomainError` in Shipping.** An item heavier than any parcel fails the same
  way on every retry, so retrying would block the queue forever. The trade-off is that a genuinely
  transient domain failure would be parked too. Here none exist, because the domain is pure.
- **Delivery implies dispatch.** Carriers sometimes skip the pick-up scan. `Shipment.deliver()`
  records the missing dispatch first, so Ordering still sees `shipped` before `delivered`.

## Build, run and test

Requires Python 3.12+. There are no runtime dependencies. The dev tools are pytest, mypy and ruff.

```bash
cd projects/061-ddd-bounded-contexts
python3 -m pip install -e '.[dev]'   # or: pip install pytest mypy ruff
make check                           # ruff + mypy --strict + pytest
make demo                            # scripted walkthrough
```

`make test` runs 98 tests in about 0.2 s. They cover domain rules, the published contracts, both
ACLs, the outbox, inbox and unit of work, end-to-end flows, and the architecture rules.

## Example output

```text
$ make demo
# 1. Ordering: place an order (prices and customers live here)
  KETTLE-03     2 x  39.90 USD = 79.80 USD
  DUMBBELL-10   2 x  24.50 USD = 49.00 USD
  MUG-001       4 x   8.00 USD = 32.00 USD
  total 160.80 USD
  ordering outbox:
    -> ordering.order_placed.v1

# 2. Relay -> Shipping ACL translates and books with the legacy carrier
  shipment shp-… parcels=20.000 kg, 5.400 kg
  acme consignee  Ada Lovelace|12 Analytical Way|Flat 3|London|NW1 6XE|GB
  acme pieces     ['44.10 lb', '11.91 lb']
  order=placed     shipment=booked AF0000001

# 3. Carrier scans flow back through both ACLs
  scan PU  -> order=shipped    shipment=dispatched AF0000001
  scan INF -> order=shipped    shipment=dispatched AF0000001
  scan DLV -> order=delivered  shipment=delivered AF0000001

# 4. Redelivered messages are ignored by the inbox
  replayed ordering.order_placed.v1; still exactly one shipment: True

# 5. Cancellation race: the customer cancels after pick-up
  [log] WARNING order ord-… cancelled after shipment was dispatched
  [log] WARNING conflict handling shipping.shipment_dispatched.v1: cannot mark the order shipped: order ord-… is cancelled
  order=cancelled  shipment=dispatched AF0000002
  shipping late cancellations: ['ord-…']
  ordering conflicts:          ['cannot mark the order shipped: order ord-… is cancelled']

# 6. Poison message: an item no parcel can hold is dead-lettered
  [log] ERROR dead-lettering ordering.order_placed.v1 …: ANVIL-50 weighs 50.000 kg, over the 20.000 kg parcel limit
  dead letter ordering.order_placed.v1: ANVIL-50 weighs 50.000 kg, over the 20.000 kg parcel limit
```

## Configuration

`bootstrap.Settings` holds the maximum parcel weight (default 20 kg) and the parcel-spec catalogue
(SKU to grams). Pass your own `Settings` to `build_system()`, or inject a `FakeAcmeFreightApi` to
simulate outages (`api.online = False`) and scans (`api.scan(ref, "PU")`).

## Possible extensions

- A third context, **Billing**, that consumes `order_placed` and `order_cancelled` and publishes
  `payment_captured`, so that Ordering waits for payment before Shipping books a carrier (a saga or
  process manager).
- Publish `ordering.order_placed.v2` (for example, split `street` into lines) alongside v1, and show
  a consumer migrating between versions.
- Replace the in-memory store and bus with SQLite plus a real outbox table and a polling relay, or
  with Postgres and Kafka using docker-compose.
- A second carrier adapter, with carrier selection as a domain policy based on weight and destination.
- Compensation for late cancellations: a `ReturnRequested` flow instead of only recording the conflict.
