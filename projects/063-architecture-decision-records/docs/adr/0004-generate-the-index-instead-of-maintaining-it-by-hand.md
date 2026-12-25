# 4. Generate the index instead of maintaining it by hand

Date: 2026-12-25

## Status

Accepted

## Context

A hand-written table of decisions goes stale the first time someone forgets to
update it.

## Decision

`adr index` regenerates `README.md` in the ADR directory from the records: a
table plus a Mermaid graph of relationships. The output is deterministic so it
can be committed and reviewed as a diff.

## Consequences

The index is always correct when regenerated, and CI can fail if it is stale.
Manual edits to the index are lost, which the generated header warns about.
