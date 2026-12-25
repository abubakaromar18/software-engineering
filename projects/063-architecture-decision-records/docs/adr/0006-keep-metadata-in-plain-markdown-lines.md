# 6. Keep metadata in plain Markdown lines

Date: 2026-12-25

## Status

Accepted

Supersedes [5. Use YAML front matter for metadata](0005-use-yaml-front-matter-for-metadata.md)
Amends [2. Keep the Markdown format compatible with adr-tools](0002-keep-the-markdown-format-compatible-with-adr-tools.md)

## Context

ADR 5 proposed YAML front matter. Review showed that it would break
compatibility (ADR 2) and add a YAML parser as the tool's first dependency.

## Decision

Keep metadata as plain Markdown lines: a `Date:` line, the first line of the
Status section as the status, and `Verb [N. Title](file.md)` lines as links.
Unrecognised status lines are preserved as notes rather than dropped.

## Consequences

No dependencies and full compatibility. Arbitrary metadata is not supported;
it can go into the body as prose.
