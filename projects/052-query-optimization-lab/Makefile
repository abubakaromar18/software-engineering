# Query Optimization Lab — build, run and test targets.
#
# Connection settings come from the standard libpq environment variables
# (PGHOST, PGPORT, PGUSER, PGPASSWORD). Defaults match docker-compose.yml.

export PGHOST     ?= localhost
export PGPORT     ?= 5432
export PGUSER     ?= postgres
export PGPASSWORD ?= postgres

DB       ?= qolab
TEST_DB  ?= qolab_test
# SCALE=1 ≈ 50k customers, 300k orders, 900k order items.
SCALE    ?= 1
# EXPLAIN ANALYZE repetitions per measurement (the median is reported).
RUNS     ?= 5
PSQL     := psql -X -q -v ON_ERROR_STOP=1

.PHONY: help up down db seed lab run report test clean

help:  ## List targets
	@grep -E '^[a-z]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-8s %s\n", $$1, $$2}'

up:  ## Start PostgreSQL 16 (+pgTAP) in Docker
	docker compose up -d --wait

down:  ## Stop the container and delete its volume
	docker compose down -v

db:  ## (Re)create the lab database with schema, seed data and harness
	dropdb --if-exists $(DB) && createdb $(DB)
	$(PSQL) -d $(DB) -f sql/00_schema.sql
	$(PSQL) -d $(DB) -v scale=$(SCALE) -f sql/01_seed.sql
	$(PSQL) -d $(DB) -f sql/02_lab.sql -f sql/03_cases.sql

run:  ## Run every case and print the summary
	$(PSQL) -d $(DB) -c "SELECT count(*) AS cases_run FROM lab.run_all($(RUNS))" \
	                 -c "SELECT id, slug, before_ms, after_ms, speedup, before_buffers, after_buffers, equivalent, before_as_expected, after_as_expected FROM lab.report"

report:  ## Regenerate FINDINGS.md from the latest results
	$(PSQL) -At -d $(DB) -f sql/report.sql > FINDINGS.md
	@echo "wrote FINDINGS.md"

lab: db run report  ## Full pipeline: build DB, run cases, write FINDINGS.md

test:  ## Build a small test DB and run the pgTAP suite
	dropdb --if-exists $(TEST_DB) && createdb $(TEST_DB)
	$(PSQL) -d $(TEST_DB) -f sql/00_schema.sql
	$(PSQL) -d $(TEST_DB) -v scale=0.2 -f sql/01_seed.sql
	$(PSQL) -d $(TEST_DB) -f sql/02_lab.sql -f sql/03_cases.sql
	pg_prove -d $(TEST_DB) test/*.sql

clean:  ## Drop both databases
	dropdb --if-exists $(DB); dropdb --if-exists $(TEST_DB)
