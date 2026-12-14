-- =============================================================================
-- 02_lab.sql — the measurement harness, written in plain SQL + PL/pgSQL.
--
-- A lab "case" is a row in lab.cases describing a slow query and its fix.
-- lab.run_case() executes the experiment end to end:
--
--   reset ─▶ setup_ddl ─▶ measure(before) ─▶ fix_ddl + ANALYZE ─▶ measure(after)
--         ─▶ check result equivalence ─▶ record in lab.results ─▶ reset
--
-- Design notes
--   * Every index the lab creates is named lab_* so lab.reset() can drop them
--     all; cases therefore never leak indexes into each other.
--   * Timing is the *median* of N EXPLAIN ANALYZE runs after a warm-up run,
--     so a single noisy run cannot skew the result.
--   * Shared-buffer counts (pages touched) are recorded alongside time. They
--     are hardware-independent and deterministic, which is why the automated
--     tests assert on buffers rather than milliseconds.
--   * Parallel query is disabled inside a case (SET LOCAL) so plans and
--     numbers are reproducible on any machine regardless of core count.
-- =============================================================================

\set ON_ERROR_STOP on
SET client_min_messages = warning;

DROP SCHEMA IF EXISTS lab CASCADE;
CREATE SCHEMA lab;

CREATE TABLE lab.cases (
    id             integer PRIMARY KEY,
    slug           text    NOT NULL UNIQUE,
    title          text    NOT NULL,
    problem        text    NOT NULL,          -- why the original query is slow
    query_before   text    NOT NULL,
    query_after    text,                      -- NULL ⇒ same query, only DDL changes
    setup_ddl      text,                      -- applied before BOTH measurements
    fix_ddl        text,                      -- applied before the "after" measurement
    expect_before  text    NOT NULL,          -- regex the "before" plan must match
    expect_after   text    NOT NULL,          -- regex the "after" plan must match
    forbid_after   text,                      -- regex the "after" plan must NOT match
    lesson         text    NOT NULL,
    CHECK (query_after IS NOT NULL OR fix_ddl IS NOT NULL)  -- a case must change something
);

CREATE TABLE lab.results (
    id              bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    case_id         integer     NOT NULL REFERENCES lab.cases (id),
    run_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    runs            integer     NOT NULL,
    before_ms       numeric     NOT NULL,
    after_ms        numeric     NOT NULL,
    before_buffers  bigint      NOT NULL,
    after_buffers   bigint      NOT NULL,
    before_nodes    text[]      NOT NULL,
    after_nodes     text[]      NOT NULL,
    before_plan     text        NOT NULL,
    after_plan      text        NOT NULL,
    index_bytes     bigint      NOT NULL,     -- net index storage added by fix_ddl (may be < 0)
    equivalent      boolean     NOT NULL      -- both queries return the same multiset
);

-- One measurement of one query.
CREATE TYPE lab.measurement AS (
    median_ms  numeric,
    buffers    bigint,     -- shared hit + read, inclusive of all plan nodes
    nodes      text[],     -- pre-order list of "Node Type using index on relation"
    plan_text  text        -- human-readable plan for the findings report
);

-- -----------------------------------------------------------------------------
-- Pure helpers (no side effects; unit-tested directly)
-- -----------------------------------------------------------------------------

-- Strip whitespace and trailing semicolons so case queries can be embedded
-- in EXPLAIN / EXCEPT ALL without syntax errors.
CREATE FUNCTION lab.normalize_query(q text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT
RETURN regexp_replace(btrim(q, E' \t\r\n'), '[;\s]+$', '');

-- Flatten an EXPLAIN (FORMAT JSON) "Plan" object into a pre-order list of
-- readable node labels, e.g. 'Index Scan using orders_pkey on orders'.
CREATE FUNCTION lab.plan_nodes(plan jsonb) RETURNS text[]
LANGUAGE sql IMMUTABLE STRICT
BEGIN ATOMIC
    WITH RECURSIVE walk(node, path) AS (
        SELECT plan, ARRAY[1]::bigint[]
        UNION ALL
        SELECT child.value, walk.path || child.ordinality
        FROM walk
        CROSS JOIN LATERAL jsonb_array_elements(walk.node -> 'Plans')
             WITH ORDINALITY AS child(value, ordinality)
    )
    SELECT coalesce(array_agg(
               (node ->> 'Node Type')
               || coalesce(' using ' || (node ->> 'Index Name'), '')
               || coalesce(' on '    || (node ->> 'Relation Name'), '')
               ORDER BY path),
           ARRAY[]::text[])
    FROM walk;
END;

-- Does any node label in a plan match the regex?
CREATE FUNCTION lab.plan_matches(nodes text[], pattern text) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT
RETURN EXISTS (SELECT 1 FROM unnest(nodes) AS n WHERE n ~ pattern);

-- -----------------------------------------------------------------------------
-- Side-effecting helpers
-- -----------------------------------------------------------------------------

-- Drop every index the lab created. Called before and after each case.
CREATE FUNCTION lab.reset() RETURNS integer
LANGUAGE plpgsql AS $$
DECLARE
    idx     record;
    dropped integer := 0;
BEGIN
    FOR idx IN
        SELECT schemaname, indexname
        FROM pg_indexes
        WHERE schemaname = 'shop' AND indexname LIKE 'lab\_%'
    LOOP
        EXECUTE format('DROP INDEX %I.%I', idx.schemaname, idx.indexname);
        dropped := dropped + 1;
    END LOOP;
    RETURN dropped;
END;
$$;

-- Total on-disk size of lab-created indexes, in bytes.
CREATE FUNCTION lab.index_bytes() RETURNS bigint
LANGUAGE sql STABLE
RETURN (SELECT coalesce(sum(pg_relation_size(format('%I.%I', schemaname, indexname)::regclass)), 0)
        FROM pg_indexes
        WHERE schemaname = 'shop' AND indexname LIKE 'lab\_%');

-- Run EXPLAIN (ANALYZE, BUFFERS) `runs` times after one warm-up execution and
-- return the median execution time plus buffers / plan shape of the last run.
CREATE FUNCTION lab.measure(query text, runs integer DEFAULT 5)
RETURNS lab.measurement
LANGUAGE plpgsql AS $$
DECLARE
    q        text := lab.normalize_query(query);
    doc      json;
    root     jsonb;
    times    numeric[] := '{}';
    result   lab.measurement;
    line     text;
    lines    text[] := '{}';
BEGIN
    IF runs < 1 THEN
        RAISE EXCEPTION 'runs must be >= 1 (got %)', runs;
    END IF;

    EXECUTE 'EXPLAIN (ANALYZE, FORMAT JSON) ' || q INTO doc;  -- warm-up: populate cache

    FOR i IN 1..runs LOOP
        EXECUTE 'EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) ' || q INTO doc;
        root  := (doc::jsonb) -> 0;
        times := times || (root ->> 'Execution Time')::numeric;
    END LOOP;

    SELECT round(percentile_cont(0.5) WITHIN GROUP (ORDER BY t)::numeric, 3)
    INTO result.median_ms
    FROM unnest(times) AS t;

    result.buffers := coalesce((root -> 'Plan' ->> 'Shared Hit Blocks')::bigint, 0)
                    + coalesce((root -> 'Plan' ->> 'Shared Read Blocks')::bigint, 0);
    result.nodes   := lab.plan_nodes(root -> 'Plan');

    -- Timing-free text plan: stable enough to paste into documentation.
    FOR line IN EXECUTE 'EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) ' || q LOOP
        lines := lines || line;
    END LOOP;
    result.plan_text := array_to_string(lines, E'\n');

    RETURN result;
END;
$$;

-- True when both queries return exactly the same multiset of rows.
-- An optimization that changes the answer is a bug, not an optimization.
CREATE FUNCTION lab.results_equivalent(a text, b text) RETURNS boolean
LANGUAGE plpgsql AS $$
DECLARE
    same boolean;
BEGIN
    EXECUTE format(
        'SELECT NOT EXISTS ((%1$s) EXCEPT ALL (%2$s)) AND NOT EXISTS ((%2$s) EXCEPT ALL (%1$s))',
        lab.normalize_query(a), lab.normalize_query(b))
    INTO same;
    RETURN same;
END;
$$;

-- -----------------------------------------------------------------------------
-- The experiment driver
-- -----------------------------------------------------------------------------

CREATE FUNCTION lab.run_case(p_case_id integer, runs integer DEFAULT 5)
RETURNS lab.results
LANGUAGE plpgsql AS $$
DECLARE
    c          lab.cases;
    q_after    text;
    before     lab.measurement;
    after      lab.measurement;
    base_bytes bigint;
    rec        lab.results;
BEGIN
    SELECT * INTO c FROM lab.cases WHERE id = p_case_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'unknown lab case %', p_case_id USING ERRCODE = 'no_data_found';
    END IF;
    q_after := coalesce(c.query_after, c.query_before);

    -- Reproducibility over raw speed: one process, no parallel workers.
    PERFORM set_config('max_parallel_workers_per_gather', '0', true);

    PERFORM lab.reset();
    IF c.setup_ddl IS NOT NULL THEN
        EXECUTE c.setup_ddl;
    END IF;
    ANALYZE shop.customers, shop.products, shop.orders, shop.order_items;
    base_bytes := lab.index_bytes();

    before := lab.measure(c.query_before, runs);

    IF c.fix_ddl IS NOT NULL THEN
        EXECUTE c.fix_ddl;
        -- Expression indexes only get statistics after ANALYZE.
        ANALYZE shop.customers, shop.products, shop.orders, shop.order_items;
    END IF;

    after := lab.measure(q_after, runs);

    INSERT INTO lab.results (case_id, runs, before_ms, after_ms, before_buffers, after_buffers,
                             before_nodes, after_nodes, before_plan, after_plan,
                             index_bytes, equivalent)
    VALUES (c.id, runs, before.median_ms, after.median_ms, before.buffers, after.buffers,
            before.nodes, after.nodes, before.plan_text, after.plan_text,
            lab.index_bytes() - base_bytes,
            lab.results_equivalent(c.query_before, q_after))
    RETURNING * INTO rec;

    PERFORM lab.reset();
    RETURN rec;
END;
$$;

CREATE FUNCTION lab.run_all(runs integer DEFAULT 5)
RETURNS SETOF lab.results
LANGUAGE plpgsql AS $$
DECLARE
    case_id integer;
BEGIN
    FOR case_id IN SELECT id FROM lab.cases ORDER BY id LOOP
        RETURN NEXT lab.run_case(case_id, runs);
    END LOOP;
END;
$$;

-- Latest result per case, joined with its expectations.
CREATE VIEW lab.report AS
SELECT DISTINCT ON (c.id)
       c.id, c.slug, c.title,
       r.before_ms, r.after_ms,
       round(r.before_ms / nullif(r.after_ms, 0), 1)          AS speedup,
       r.before_buffers, r.after_buffers,
       r.index_bytes, r.equivalent,
       lab.plan_matches(r.before_nodes, c.expect_before)       AS before_as_expected,
       lab.plan_matches(r.after_nodes,  c.expect_after)
         AND NOT coalesce(lab.plan_matches(r.after_nodes, c.forbid_after), false)
                                                                AS after_as_expected,
       r.run_at
FROM lab.cases AS c
JOIN lab.results AS r ON r.case_id = c.id
ORDER BY c.id, r.run_at DESC, r.id DESC;
