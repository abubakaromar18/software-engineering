-- =============================================================================
-- 03_cases.sql — the catalogue of slow queries and their fixes.
--
-- Each case isolates ONE technique. Queries use only literals so results are
-- deterministic for a given seed and the before/after outputs can be compared
-- row-for-row by lab.results_equivalent().
-- =============================================================================

\set ON_ERROR_STOP on

TRUNCATE lab.results, lab.cases;

INSERT INTO lab.cases (id, slug, title, problem, query_before, query_after,
                       setup_ddl, fix_ddl, expect_before, expect_after, forbid_after, lesson)
VALUES
-- 1 ---------------------------------------------------------------------------
(1, 'unindexed-foreign-key', 'Index the foreign key',
 'PostgreSQL indexes the referenced side of a foreign key (the primary key) but '
 'never the referencing column. Looking up one customer''s orders scans every order.',
 $q$SELECT id, status, created_at, total_cents
    FROM shop.orders
    WHERE customer_id = 4242$q$,
 NULL,
 NULL,
 $d$CREATE INDEX lab_orders_customer_id ON shop.orders (customer_id)$d$,
 'Seq Scan on orders',
 '(Index|Bitmap Index) Scan using lab_orders_customer_id',
 'Seq Scan',
 'Index foreign-key columns you filter or join on. It also speeds up ON DELETE '
 'checks on the parent table, which otherwise scan the child table per deleted row.'),

-- 2 ---------------------------------------------------------------------------
(2, 'expression-index', 'Match the index to the expression',
 'A plain B-tree on email already exists, but the query filters on lower(email). '
 'The planner can only use an index whose definition matches the predicate expression.',
 $q$SELECT id, email
    FROM shop.customers
    WHERE lower(email) = 'user4242@example.com'$q$,
 NULL,
 $d$CREATE INDEX lab_customers_email ON shop.customers (email)$d$,
 $d$CREATE INDEX lab_customers_lower_email ON shop.customers (lower(email))$d$,
 'Seq Scan on customers',
 '(Index|Bitmap Index) Scan using lab_customers_lower_email',
 'Seq Scan',
 'Wrapping an indexed column in a function hides it from the index. Either index '
 'the expression or normalise the data on write (e.g. a citext column or a '
 'lower-cased generated column).'),

-- 3 ---------------------------------------------------------------------------
(3, 'partial-index-top-n', 'Partial index for a hot subset + ORDER BY',
 'Only ~2% of orders are pending, yet "oldest 50 pending orders" scans all orders '
 'and sorts the matches before applying LIMIT.',
 $q$SELECT id, customer_id, created_at
    FROM shop.orders
    WHERE status = 'pending'
    ORDER BY created_at, id
    LIMIT 50$q$,
 NULL,
 NULL,
 $d$CREATE INDEX lab_orders_pending_created
      ON shop.orders (created_at, id) WHERE status = 'pending'$d$,
 'Sort',
 'Index Scan using lab_orders_pending_created',
 'Sort|Seq Scan',
 'A partial index stores only the rows a hot query cares about, so it is a '
 'fraction of the size of a full index and cheaper to maintain. Ordering its '
 'key columns like the ORDER BY lets LIMIT stop after 50 index entries with no sort.'),

-- 4 ---------------------------------------------------------------------------
(4, 'covering-index', 'Covering index → Index Only Scan',
 'An index on product_id exists, but every match still requires a random heap '
 'page read to fetch quantity.',
 $q$SELECT sum(quantity)
    FROM shop.order_items
    WHERE product_id = 77$q$,
 NULL,
 $d$CREATE INDEX lab_items_product_id ON shop.order_items (product_id)$d$,
 $d$DROP INDEX shop.lab_items_product_id;
    CREATE INDEX lab_items_product_incl_qty
      ON shop.order_items (product_id) INCLUDE (quantity)$d$,
 '(Bitmap Heap Scan|Index Scan) .*on order_items',
 'Index Only Scan using lab_items_product_incl_qty',
 'Bitmap Heap Scan|Seq Scan',
 'INCLUDE adds payload columns to the leaf pages without making them part of the '
 'key. Trade-offs: INCLUDE indexes cannot use B-tree deduplication, so they are '
 'much larger than the plain index they replace, and Index Only Scans depend on '
 'the visibility map, so they need (auto)vacuum to keep up with writes.'),

-- 5 ---------------------------------------------------------------------------
(5, 'keyset-pagination', 'Keyset pagination instead of OFFSET',
 'OFFSET 45000 still has to read and discard 45,000 rows before returning 20; '
 'deep pages get linearly slower.',
 $q$SELECT id, customer_id, created_at
    FROM shop.orders
    ORDER BY id
    LIMIT 20 OFFSET 45000$q$,
 $q$SELECT id, customer_id, created_at
    FROM shop.orders
    WHERE id > 45000
    ORDER BY id
    LIMIT 20$q$,
 NULL,
 NULL,
 'Index Scan using orders_pkey on orders',
 'Index Scan using orders_pkey on orders',
 'Sort|Seq Scan',
 'Same index, same plan shape — the win comes from seeking straight to the page '
 'boundary. The cost: clients pass the last seen key instead of a page number, '
 'and you cannot jump to an arbitrary page.'),

-- 6 ---------------------------------------------------------------------------
(6, 'trigram-substring-search', 'Trigram GIN index for ILIKE ''%…%''',
 'A leading wildcard defeats B-tree indexes entirely; every customer is checked.',
 $q$SELECT id, email
    FROM shop.customers
    WHERE email ILIKE '%ser4242%'$q$,
 NULL,
 NULL,
 $d$CREATE INDEX lab_customers_email_trgm
      ON shop.customers USING gin (email gin_trgm_ops)$d$,
 'Seq Scan on customers',
 'Bitmap Index Scan using lab_customers_email_trgm',
 'Seq Scan',
 'pg_trgm splits strings into 3-character grams so substring and similarity '
 'searches become index lookups. GIN indexes are larger and slower to update '
 'than B-trees — check index_bytes before adding one to a write-heavy table.'),

-- 7 ---------------------------------------------------------------------------
(7, 'sargable-range-predicate', 'Make the predicate sargable',
 'An index on created_at exists, but casting the column (created_at::date) means '
 'the planner must compute the cast for every row.',
 $q$SELECT id, total_cents
    FROM shop.orders
    WHERE created_at::date = date '2025-06-01'$q$,
 $q$SELECT id, total_cents
    FROM shop.orders
    WHERE created_at >= timestamptz '2025-06-01'
      AND created_at <  timestamptz '2025-06-02'$q$,
 $d$CREATE INDEX lab_orders_created_at ON shop.orders (created_at)$d$,
 NULL,
 'Seq Scan on orders',
 '(Index|Bitmap Index) Scan using lab_orders_created_at',
 'Seq Scan',
 'No new index — only a rewrite. Keep the bare column on one side of the '
 'comparison and move the arithmetic to the constant side. (Both forms are '
 'evaluated in the session time zone, so they return identical rows.)');
