# 5. Use YAML front matter for metadata

Date: 2026-12-25

## Status

Superseded

Superseded by [6. Keep metadata in plain Markdown lines](0006-keep-metadata-in-plain-markdown-lines.md)

## Context

Status and links could live in YAML front matter, which is easy to parse and
supports arbitrary metadata.

## Decision

Proposed: put number, status, date and links in a front-matter block.

## Consequences

Machine-friendly, but front matter renders as a table or is hidden on many
viewers, and it breaks compatibility with existing adr-tools logs.
