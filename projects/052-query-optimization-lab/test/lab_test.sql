-- =============================================================================
-- lab_test.sql — pgTAP suite for the harness and every lab case.
--
-- Run with:  pg_prove -d qolab_test test/*.sql   (see `make test`)
--
-- Everything runs inside a transaction that is rolled back, so the test
-- database is left untouched. Assertions use plan shape, buffer counts and
-- result equivalence — never wall-clock time, which is machine-dependent.
-- =============================================================================

\set ON_ERROR_STOP on
\set QUIET on
SET client_min_messages = warning;
CREATE EXTENSION IF NOT EXISTS pgtap;

BEGIN;

SELECT plan(39);

-- ---------------------------------------------------------------------------
-- Pure helpers
-- ---------------------------------------------------------------------------

SELECT is(lab.normalize_query(E'  SELECT 1;  \n'), 'SELECT 1',
          'normalize_query strips whitespace and trailing semicolons');
SELECT is(lab.normalize_query('SELECT '';'''), 'SELECT '';''',
          'normalize_query keeps semicolons inside the statement');

SELECT is(
    lab.plan_nodes('{
        "Node Type": "Limit",
        "Plans": [
          {"Node Type": "Sort",
           "Plans": [{"Node Type": "Seq Scan", "Relation Name": "orders"}]},
          {"Node Type": "Index Scan", "Index Name": "ix", "Relation Name": "t"}
        ]}'::jsonb),
    ARRAY['Limit', 'Sort', 'Seq Scan on orders', 'Index Scan using ix on t'],
    'plan_nodes flattens a plan tree in pre-order with readable labels');

SELECT is(lab.plan_nodes('{"Node Type": "Result"}'::jsonb), ARRAY['Result'],
          'plan_nodes handles a leaf-only plan');

SELECT ok(lab.plan_matches(ARRAY['Limit', 'Seq Scan on orders'], 'Seq Scan'),
          'plan_matches finds a matching node');
SELECT ok(NOT lab.plan_matches(ARRAY['Limit'], 'Seq Scan'),
          'plan_matches returns false when nothing matches');

-- ---------------------------------------------------------------------------
-- Side-effecting helpers
-- ---------------------------------------------------------------------------

CREATE INDEX lab_tmp_probe ON shop.products (category);
SELECT cmp_ok(lab.index_bytes(), '>', 0::bigint, 'index_bytes counts lab_* indexes');
SELECT is(lab.reset(), 1, 'reset drops lab_* indexes');
SELECT hasnt_index('shop', 'products', 'lab_tmp_probe', 'probe index is gone after reset');
SELECT has_index('shop', 'products', 'products_sku_key', 'reset leaves non-lab indexes alone');

SELECT ok(lab.results_equivalent('SELECT 1 UNION ALL SELECT 2', 'SELECT 2 UNION ALL SELECT 1;'),
          'results_equivalent ignores row order');
SELECT ok(NOT lab.results_equivalent('SELECT 1 UNION ALL SELECT 1', 'SELECT 1'),
          'results_equivalent compares multisets (duplicates matter)');

SELECT throws_ok('SELECT lab.measure(''SELECT 1'', 0)', 'P0001', NULL,
                 'measure rejects runs < 1');
SELECT throws_ok('SELECT lab.run_case(999)', 'P0002', NULL,
                 'run_case rejects unknown case ids');

SELECT ok((lab.measure('SELECT count(*) FROM shop.products', 1)).nodes
              @> ARRAY['Seq Scan on products'],
          'measure reports plan nodes of the measured query');

-- ---------------------------------------------------------------------------
-- Every catalogued case: plan changes as documented, work shrinks,
-- answers stay identical. Run each case once (runs=1 keeps the suite fast).
-- ---------------------------------------------------------------------------

CREATE TEMP TABLE outcome AS
SELECT r.*, c.slug, c.expect_before, c.expect_after, c.forbid_after
FROM lab.cases AS c
CROSS JOIN LATERAL lab.run_case(c.id, 1) AS r;

SELECT is((SELECT count(*)::int FROM outcome), 7, 'all seven cases ran');

SELECT ok(lab.plan_matches(before_nodes, expect_before),
          format('case %s (%s): before-plan matches /%s/', case_id, slug, expect_before))
FROM outcome ORDER BY case_id;

SELECT ok(lab.plan_matches(after_nodes, expect_after)
            AND NOT coalesce(lab.plan_matches(after_nodes, forbid_after), false),
          format('case %s (%s): after-plan matches /%s/ and avoids /%s/',
                 case_id, slug, expect_after, coalesce(forbid_after, '-')))
FROM outcome ORDER BY case_id;

SELECT ok(after_buffers * 3 < before_buffers,
          format('case %s (%s): fix touches at least 3x fewer pages (%s -> %s)',
                 case_id, slug, before_buffers, after_buffers))
FROM outcome ORDER BY case_id;

SELECT is((SELECT count(*)::int FROM outcome WHERE equivalent), 7,
          'every optimisation returns exactly the same rows');

SELECT is(lab.index_bytes(), 0::bigint, 'run_case leaves no lab indexes behind');

SELECT * FROM finish();
ROLLBACK;
