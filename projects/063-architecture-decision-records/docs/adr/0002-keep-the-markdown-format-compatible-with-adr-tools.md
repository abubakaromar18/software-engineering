# 2. Keep the Markdown format compatible with adr-tools

Date: 2026-12-25

## Status

Accepted

Amended by [6. Keep metadata in plain Markdown lines](0006-keep-metadata-in-plain-markdown-lines.md)

## Context

Many teams already keep ADRs in the layout popularised by Nat Pryce's adr-tools:
numbered files such as `0001-title.md`, a `# N. Title` heading, a `Date:` line
and a `## Status` section. A new tool with its own format would strand those logs.

## Decision

Read and write exactly that layout. Everything after the Status section is
treated as free-form prose and preserved byte-for-byte.

## Consequences

Existing decision logs work without migration, and the files read naturally on
GitHub. The format is line-oriented, so the parser has to be strict about the
header and lenient about the body.
