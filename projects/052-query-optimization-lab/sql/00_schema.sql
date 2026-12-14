-- =============================================================================
-- 00_schema.sql — the "shop" schema the lab experiments run against.
--
-- The schema is deliberately *under-indexed*: only primary keys and the
-- natural-key UNIQUE constraint on products.sku exist.
-- Foreign keys are declared (PostgreSQL does NOT index the referencing side
-- automatically), which reproduces one of the most common production problems.
-- Every extra index in this project is created by a lab case so its effect
-- can be measured in isolation.
-- =============================================================================

\set ON_ERROR_STOP on
SET client_min_messages = warning;

DROP SCHEMA IF EXISTS shop CASCADE;
CREATE SCHEMA shop;

-- pg_trgm powers the trigram (substring search) case. Extensions are
-- database-wide, so this is idempotent rather than schema-scoped.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE shop.customers (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email       text        NOT NULL,        -- stored mixed-case on purpose
    full_name   text        NOT NULL,
    country     char(2)     NOT NULL,
    created_at  timestamptz NOT NULL
);

CREATE TABLE shop.products (
    id           bigint  GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sku          text    NOT NULL UNIQUE,
    name         text    NOT NULL,
    category     text    NOT NULL,
    price_cents  integer NOT NULL CHECK (price_cents > 0)
);

CREATE TABLE shop.orders (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id  bigint      NOT NULL REFERENCES shop.customers (id),  -- no index!
    status       text        NOT NULL
                 CHECK (status IN ('pending', 'shipped', 'delivered', 'cancelled')),
    created_at   timestamptz NOT NULL,
    total_cents  integer     NOT NULL CHECK (total_cents >= 0)
);

CREATE TABLE shop.order_items (
    order_id          bigint  NOT NULL REFERENCES shop.orders (id),
    line_no           integer NOT NULL,
    product_id        bigint  NOT NULL REFERENCES shop.products (id),  -- no index!
    quantity          integer NOT NULL CHECK (quantity > 0),
    unit_price_cents  integer NOT NULL CHECK (unit_price_cents > 0),
    PRIMARY KEY (order_id, line_no)
);
