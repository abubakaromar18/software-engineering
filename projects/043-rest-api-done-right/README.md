# 043 · REST API Done Right

A FastAPI **bookshelf** API that focuses on the HTTP details most CRUD demos skip:
cursor pagination, filtering and sorting, ETags with conditional requests,
JSON Merge Patch, and one consistent error format (RFC 9457 `application/problem+json`).
It also ships accurate OpenAPI docs.

| Concern | What the API does |
|---|---|
| Pagination | Opaque keyset cursors, `next_cursor` in the body, plus an RFC 8288 `Link: <…>; rel="next"` header |
| Filtering | `author`, `genre`, `year_min`/`year_max`, repeatable `tag`, title substring `q` |
| Sorting | `sort=-year,title` (multi-field, mixed directions, id as tie-breaker) |
| Caching | Strong `ETag` on items, weak `ETag` on collections; `If-None-Match` → `304` |
| Concurrency | `If-Match` required on PUT/PATCH/DELETE (`428` if missing, `412` if stale) |
| Partial update | `PATCH` with `application/merge-patch+json` (RFC 7396) |
| Errors | Every 4xx/5xx is `application/problem+json`, with per-field `errors` on `422` |
| Docs | `/docs` (Swagger UI), `/redoc`, `/openapi.json`; error bodies documented as problem+json |

## Concepts and design decisions

**Layered architecture.** `routes` handles HTTP only (headers, status codes, links).
`service` holds the use cases (preconditions, merge-patch rules, page-size limits).
`repository` is a persistence *port* (a `Protocol`) with an in-memory adapter.
`problems` is the only module that maps exceptions to HTTP. `app.create_app` is the
composition root, and tests build the app with their own settings and repository
instead of monkey-patching globals.

**Keyset pagination instead of offset.** `?offset=20` shifts when rows are inserted
or deleted, so clients see duplicates or miss items. A cursor encodes the sort-key
values of the last item returned, and the next page is "everything strictly after
that key". This stays stable while the collection changes (there's a test for it),
and maps onto an indexed `WHERE (year, title, id) > (…)` in SQL. The *trade-offs*:
clients can't jump to page 7, and there's no `total` count. Counts are often the
slowest query on a large table, so they're deliberately omitted.

**Cursors are opaque and bound to their query.** A cursor is base64url JSON that
carries a fingerprint of the filter and sort it was issued for. Reusing it with
different parameters returns a `400` instead of a silently wrong page. Cursors aren't
signed: tampering can only make a client skip ahead in data it can already read.
If that mattered, signing them with an HMAC would be the fix (see extensions).

**Content-hash ETags.** An ETag is a SHA-256 of the canonical JSON representation,
so it changes exactly when anything a client can see changes. Item tags are
*strong*. Collection tags are *weak* (`W/"…"`) because they promise semantic, not
byte-level, equivalence. Following RFC 9110, `If-Match` uses strong comparison
(a weak tag never matches) and `If-None-Match` uses weak comparison.

**Preventing lost updates end to end.** `If-Match` is checked against the current
representation, and the write is then a **compare-and-swap** on the record's
internal version number. This closes the race between "check" and "write": two
clients holding the same ETag can't both succeed, even under true concurrency
(`test_only_one_concurrent_writer_wins` runs 8 threads against it).
Requiring `If-Match` (`428 Precondition Required`) is configurable. It's safer, but
it costs clients an extra round trip.

**Merge patch re-validates the whole document.** The patch is applied to the current
fields and the *result* is validated with the same model as `PUT`. A patch can't remove
a required field (`{"title": null}` → `422`), add server-managed fields (`{"id": …}` →
`422`), or leave the book in any state a full replace would reject. Merge Patch was
chosen over JSON Patch (RFC 6902) because it's simpler for clients. The trade-off is
that it can't express "set to null" for a nullable field or edit individual array
elements.

**One error format.** Domain errors, request validation errors, framework errors
(unknown route, `405` with `Allow`), and unexpected crashes all render as
`application/problem+json` with `type`, `title`, `status`, `detail` and `instance`.
Unhandled exceptions are logged server-side, and the client gets a generic `500`
with no internal details (tested with a fake leaked password).

**Validation and normalisation at the edge.** Pydantic models reject unknown fields
(`extra="forbid"`), so client typos fail loudly instead of being dropped. Tags are
trimmed, lower-cased and de-duplicated, and ISBN uniqueness is enforced atomically
inside the repository lock (`409 Conflict`).

**Fail-fast configuration.** `Settings` is an immutable value object read from
`BOOKSHELF_*` environment variables. Invalid values (a non-numeric port, page sizes
out of order) raise at startup rather than on the first request.

## Architecture

```mermaid
flowchart LR
    C[HTTP client] -->|JSON / merge-patch+json| R[routes.py<br/>HTTP mapping]
    R --> S[service.py<br/>use cases, preconditions]
    S --> Q[query.py<br/>filter · sort · keyset cursor]
    S --> E[etag.py<br/>tags + comparisons]
    S --> M[merge_patch.py<br/>RFC 7396]
    S --> P[(BookRepository<br/>Protocol)]
    P -.implements.- IM[InMemoryBookRepository<br/>lock + CAS versions]
    R -. exceptions .-> PR[problems.py<br/>→ problem+json]
    A[app.py<br/>composition root] --> R & S & IM & PR
```

```
src/bookshelf/
├── app.py          # create_app(): wiring, OpenAPI fix-up, /healthz, uvicorn entry point
├── config.py       # Settings from BOOKSHELF_* env vars, validated
├── models.py       # Pydantic schemas: BookFields, Book, BookPage, Problem
├── routes.py       # /v1/books endpoints (thin)
├── service.py      # BookService: preconditions, patch, listing
├── query.py        # BookFilter, sort parsing, keyset pagination, cursors
├── etag.py         # ETag computation, If-Match / If-None-Match semantics
├── merge_patch.py  # RFC 7396 implementation
├── repository.py   # BookRepository protocol + thread-safe in-memory adapter
├── problems.py     # exception → problem+json table and handlers
├── exceptions.py   # application exception hierarchy
└── seed.py         # optional demo data
```

## Build, run, test

Requires Python 3.10+.

```bash
make install        # pip install -e ".[test]"
make test           # pytest: 85 tests
make run-demo       # serves on http://127.0.0.1:8000 with 7 seeded books
```

Then open <http://127.0.0.1:8000/docs> for the interactive OpenAPI UI.

| Variable | Default | Meaning |
|---|---|---|
| `BOOKSHELF_DEFAULT_PAGE_SIZE` | `20` | Page size when `limit` is omitted |
| `BOOKSHELF_MAX_PAGE_SIZE` | `100` | Upper bound for `limit` |
| `BOOKSHELF_REQUIRE_IF_MATCH` | `true` | Reject unconditional writes with `428` |
| `BOOKSHELF_PROBLEM_BASE_URI` | `https://bookshelf.example/problems/` | Prefix for problem `type` URIs |
| `BOOKSHELF_SEED_DEMO_DATA` | `false` | Load demo books at startup |
| `BOOKSHELF_HOST` / `BOOKSHELF_PORT` | `127.0.0.1` / `8000` | Bind address |

### Tests

| File | Covers |
|---|---|
| `test_api.py` | Full HTTP behaviour: status codes, headers, 304/412/428, Link walking, problem bodies, OpenAPI |
| `test_query.py` | Sort parsing, conjunctive filters, keyset pagination completeness, cursor binding/tampering |
| `test_etag.py` | Strong vs weak comparison, `*`, multi-tag headers |
| `test_merge_patch.py` | All RFC 7396 Appendix A examples, immutability of inputs |
| `test_repository.py` | CAS versioning, ISBN uniqueness, 8-thread write race |
| `test_config.py` | Env parsing and fail-fast validation |

## Example session

Output below was captured from a running server (`BOOKSHELF_DEFAULT_PAGE_SIZE=2`, seeded); bodies are abbreviated.

```http
GET /v1/books?genre=technology&sort=-year,title

HTTP/1.1 200 OK
content-type: application/json
etag: W/"10bb4bb9cea73b5097e0c7f745fdc32d"
link: <http://127.0.0.1:8000/v1/books?genre=technology&sort=-year%2Ctitle&cursor=eyJrIjpbMTk5OS…>; rel="next"

{"items": [{"title": "Designing Data-Intensive Applications", "year": 2017, …},
           {"title": "Refactoring", "year": 1999, …}],
 "limit": 2, "next_cursor": "eyJrIjpbMTk5OS…"}
```

A typical safe update:

```bash
# 1. read and remember the ETag
curl -si localhost:8000/v1/books/$ID | grep -i etag        # etag: "5f1c…"
# 2. conditional merge patch
curl -si -X PATCH localhost:8000/v1/books/$ID \
     -H 'content-type: application/merge-patch+json' \
     -H 'If-Match: "5f1c…"' -d '{"tags": ["classic"], "isbn": null}'
# 3. replaying step 2 with the old ETag now fails:
#    HTTP/1.1 412 Precondition Failed
#    content-type: application/problem+json
#    {"type": "https://bookshelf.example/problems/precondition-failed", "status": 412, …}
```

Errors always look like this:

```http
PATCH /v1/books/abc            (no If-Match, unknown id)

HTTP/1.1 404 Not Found
content-type: application/problem+json

{"type":"https://bookshelf.example/problems/not-found","title":"Resource not found",
 "status":404,"detail":"No book with id 'abc'.","instance":"/v1/books/abc"}
```

```json
// POST /v1/books with {"year": 1000, "genre": "poetry", ...}  → 422
{"type": "https://bookshelf.example/problems/validation-error",
 "title": "Request validation failed", "status": 422,
 "detail": "One or more fields are invalid.", "instance": "/v1/books",
 "errors": [{"location": "body.year",  "message": "Input should be greater than or equal to 1450"},
            {"location": "body.genre", "message": "Input should be 'fiction', 'non-fiction', …"}]}
```

## Possible extensions

- A SQL adapter (SQLite/Postgres) implementing `BookRepository`, with a composite index matching each sort.
- HMAC-signed cursors and `prev` links.
- `Idempotency-Key` support on `POST` so retried creates don't duplicate books.
- `Last-Modified` / `If-Unmodified-Since` as a coarser alternative validator.
- Sparse fieldsets (`?fields=title,author`) and content negotiation for CSV.
- Rate limiting with `429` + `Retry-After`, also rendered as problem+json.
