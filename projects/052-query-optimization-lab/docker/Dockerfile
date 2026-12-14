# PostgreSQL 16 with pgTAP (for the test suite). pg_trgm ships with the
# official image as a contrib extension.
FROM postgres:16
RUN apt-get update \
 && apt-get install -y --no-install-recommends postgresql-16-pgtap libtap-parser-sourcehandler-pgtap-perl make \
 && rm -rf /var/lib/apt/lists/*
