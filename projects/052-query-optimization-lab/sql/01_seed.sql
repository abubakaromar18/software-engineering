-- =============================================================================
-- 01_seed.sql — deterministic synthetic data.
--
-- Usage:  psql -v scale=1 -f sql/01_seed.sql
--
-- scale=1 produces ~50k customers, 5k products, 300k orders, ~900k items.
-- setseed() makes random() reproducible, so every run of the lab sees the
-- same data distribution and the documented findings can be re-derived.
-- All timestamps are anchored to a fixed epoch (not now()) for the same reason.
-- =============================================================================

\set ON_ERROR_STOP on
\if :{?scale}
\else
  \set scale 1
\endif

SELECT setseed(0.42) AS seed \gset

-- Sizes are derived once so every INSERT agrees on them.
CREATE TEMP TABLE seed_sizes AS
SELECT greatest(1000, (50000  * :scale)::int) AS n_customers,
       greatest(200,  (5000   * :scale)::int) AS n_products,
       greatest(5000, (300000 * :scale)::int) AS n_orders;

-- Customers: emails are mixed case ("User42@Example.com") so a naive
-- lower(email) lookup cannot use a plain index on email.
INSERT INTO shop.customers (email, full_name, country, created_at)
SELECT format('User%s@%s', g,
              (ARRAY['Example.com', 'Mail.test', 'Corp.invalid'])[1 + g % 3]),
       (ARRAY['Ada', 'Grace', 'Alan', 'Edsger', 'Barbara', 'Ken', 'Omar', 'Linus'])[1 + g % 8]
         || ' ' ||
       (ARRAY['Lovelace', 'Hopper', 'Turing', 'Dijkstra', 'Liskov', 'Thompson', 'Abubakar', 'Torvalds'])[1 + (g / 8) % 8],
       (ARRAY['US', 'NG', 'GB', 'DE', 'IN', 'BR', 'JP', 'CA'])[1 + (random() * 7)::int],
       timestamptz '2023-01-01' + random() * interval '700 days'
FROM generate_series(1, (SELECT n_customers FROM seed_sizes)) AS g;

INSERT INTO shop.products (sku, name, category, price_cents)
SELECT format('SKU-%s', lpad(g::text, 6, '0')),
       (ARRAY['Oak', 'Steel', 'Linen', 'Glass', 'Copper'])[1 + g % 5] || ' ' ||
       (ARRAY['Chair', 'Lamp', 'Desk', 'Shelf', 'Mug', 'Rug'])[1 + (g / 5) % 6] || ' #' || g,
       (ARRAY['furniture', 'lighting', 'kitchen', 'decor'])[1 + g % 4],
       500 + (random() * 49500)::int
FROM generate_series(1, (SELECT n_products FROM seed_sizes)) AS g;

-- Orders: status is heavily skewed (2% pending). Skew is what makes partial
-- indexes and selectivity estimates interesting.
INSERT INTO shop.orders (customer_id, status, created_at, total_cents)
SELECT 1 + (random() * ((SELECT n_customers FROM seed_sizes) - 1))::bigint,
       CASE WHEN r < 0.02 THEN 'pending'
            WHEN r < 0.10 THEN 'shipped'
            WHEN r < 0.15 THEN 'cancelled'
            ELSE 'delivered' END,
       timestamptz '2024-01-01' + random() * interval '730 days',
       0  -- filled in after items exist
FROM (SELECT random() AS r
      FROM generate_series(1, (SELECT n_orders FROM seed_sizes))) AS s;

-- 1..5 line items per order (avg 3).
INSERT INTO shop.order_items (order_id, line_no, product_id, quantity, unit_price_cents)
SELECT o.id,
       line_no,
       1 + (random() * ((SELECT n_products FROM seed_sizes) - 1))::bigint,
       1 + (random() * 4)::int,
       500 + (random() * 49500)::int
FROM shop.orders AS o
CROSS JOIN LATERAL generate_series(1, 1 + (o.id % 5)::int) AS line_no;

UPDATE shop.orders AS o
SET total_cents = t.total
FROM (SELECT order_id, sum(quantity * unit_price_cents) AS total
      FROM shop.order_items GROUP BY order_id) AS t
WHERE t.order_id = o.id;

DROP TABLE seed_sizes;

-- The UPDATE above left one dead tuple per order. Rewrite the table, then
-- VACUUM so the visibility map is set (required for Index Only Scans to skip
-- heap fetches) and ANALYZE so the planner has fresh statistics.
VACUUM FULL shop.orders;
VACUUM (ANALYZE) shop.customers, shop.products, shop.orders, shop.order_items;
