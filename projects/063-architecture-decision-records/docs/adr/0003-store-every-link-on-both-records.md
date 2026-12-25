# 3. Store every link on both records

Date: 2026-12-25

## Status

Accepted

## Context

A relationship such as "3 supersedes 1" could be stored once, on the newer
record, and derived for the older one. But a reader opening ADR 1 on GitHub
would then not learn that it is no longer in force.

## Decision

Every link is written on both records with a verb and a reverse verb
(Supersedes / Superseded by, Amends / Amended by). `adr check` verifies that
each link has a partner.

## Consequences

Each file is self-explanatory on its own. The cost is duplication that can drift
after hand edits, which is why reciprocity is one of the checks.
