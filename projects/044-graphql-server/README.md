# 044 · GraphQL Server

A schema-first GraphQL API for a small music catalog (artists → albums → tracks and
reviews), built with **Apollo Server 5** and **TypeScript**. It focuses on the
**N+1 query problem** that every naive GraphQL server has, and on fixing it with
per-request **DataLoader** batching. Every response reports how many data-store
round trips it caused, so you can see the fix working.

```
Query: artists → albums → { tracks, reviews → album }  (5 ms simulated latency per DB call)

  without DataLoader:  57 queries     68 ms
  with DataLoader:      4 queries     20 ms
```

| Concern | What the server does |
|---|---|
| Schema-first | The contract lives in [`schema/schema.graphql`](schema/schema.graphql); resolvers are written to satisfy it |
| N+1 | Six per-request DataLoaders turn "one query per parent" into "one query per relation level" |
| Observability | `extensions.dbQueries` on every response: the count and the SQL-like statements issued |
| Pagination | Relay-style `AlbumConnection` with opaque keyset cursors, `pageInfo` and `totalCount` |
| Errors | Bad requests → top-level `errors` with `BAD_USER_INPUT`; domain failures → typed `userErrors` in mutation payloads |
| Abuse protection | A custom validation rule rejects queries nested deeper than `MAX_QUERY_DEPTH` before any resolver runs |
| Custom scalar | `DateTime` (ISO-8601 on the wire, `Date` in the server) |

## The N+1 problem, concretely

GraphQL resolves a field once per parent object. For this query:

```graphql
{ artists { albums { title tracks { title } } } }
```

a resolver that simply "loads the tracks for this album" runs once per album. That's
1 query for artists, then 1 per artist for albums, then 1 per album for tracks. The
count grows with the data, not with the query.

A [DataLoader](https://github.com/graphql/dataloader) sits between resolvers and the
store. Every `load(key)` call made during the same tick of the event loop is queued,
then the whole key list goes to one batch function, which issues one
`WHERE album_id IN (...)` query. Resolver code doesn't change at all: it still
says `loaders.tracksByAlbumId.load(album.id)`.

```mermaid
sequenceDiagram
    participant R as Album.tracks resolver (×12)
    participant L as tracksByAlbumId loader
    participant S as DataStore
    R->>L: load("al1") … load("al12")  (same tick)
    Note over L: queue keys, wait for the tick to end
    L->>S: SELECT * FROM tracks WHERE album_id IN (al1 … al12)
    S-->>L: rows (any order)
    Note over L: regroup rows by key, in key order
    L-->>R: 12 track lists
```

The tests pin this down. With batching on, the nested query above costs exactly four
statements however many artists exist. With batching off it costs
`1 + 5 + 12×3 + 15 = 57`. Both modes return identical data. An `albums(first: 2)` page
and an `albums(first: 12)` page cost the same number of queries.

## Concepts and design decisions

**Schema-first.** The SDL file is the API contract and its documentation: descriptions
in it show up in any GraphQL IDE. `src/graphql/schema.ts` loads it at startup, and
`createApolloServer` pairs it with the resolver map. *Trade-off:* resolver types are
written by hand (`resolvers/types.ts` plus `satisfies` checks), so they can drift
from the SDL in ways the compiler won't catch. Tests that run real operations through
the schema catch most of that. `graphql-codegen` would close the gap completely (see
extensions).

**Loaders are per request.** `createContext` builds a fresh `QueryLog`, store
connection and set of loaders for every request. A DataLoader is also a cache, and a
cache shared between requests would serve stale data after a write and could leak one
user's data to another. Per-request loaders give deduplication within a request, and
correctness across requests comes for free.

**Batch functions honour the DataLoader contract.** A batch function must return
exactly one result per key, in key order. Databases don't promise either, so
`indexById` (one-to-one, missing → `null`) and `groupByKey` (one-to-many, missing →
`[]`) re-align rows to keys. Both have their own unit tests.

**Priming saves follow-up queries.** When `artists` or a page of `albums` is fetched,
the rows are primed into `artistById`/`albumById`. Albums loaded by artist are also
primed into `albumById` from inside the batch function (cross-loader priming). This is
why `review { album { title } }` adds no fourth-level query.

**Derived fields share loaders.** `averageRating` and `reviews` both use
`reviewsByAlbumId`, and `durationSeconds` and `tracks` both use `tracksByAlbumId`.
Asking for both costs one query, because the second `load` hits the cache.

**Mutations invalidate what they change.** `addReview` clears the album's entry in
`reviewsByAlbumId` after inserting. Without that, `addReview { review { album {
averageRating } } }` would compute the average from the cached, pre-insert list. A test
asserts the fresh value.

**Two error channels.** Malformed requests (`first: 500`, a forged cursor) are the
client's bug, so they are top-level GraphQL errors with `extensions.code =
BAD_USER_INPUT` and the argument name. Expected domain outcomes (album not found,
rating out of range) are part of the API, so mutations return them as typed data:
`userErrors { field message code }`. Clients can render these per form field, and the
schema documents them. All validation problems are reported at once, not just the
first.

**Unknown ids return `null`, not an error.** `album(id:)` is nullable, which is the
GraphQL convention for "not found". A dangling foreign key, on the other hand, is a
server bug, so `Album.artist` throws loudly instead of returning a wrong `null`.

**Keyset cursor pagination.** A cursor encodes the last item's sort key
`(releaseYear, id)`. The next page is "everything strictly after that key", so inserts
between page requests don't cause duplicates or gaps (tested). The cursor is base64url
with a type prefix: forged or foreign cursors are rejected instead of silently
returning the wrong page. *Trade-offs:* clients can't jump to page N, and `totalCount`
is an extra `COUNT(*)` that runs even when the client doesn't select it. Checking
`info` for whether the field was selected would skip that query.

**Depth limiting during validation.** The schema is cyclic (`artist → albums → artist
→ …`), so a tiny query can ask for an exponential amount of work.
`graphql/depthLimit.ts` is a standard graphql-js `ValidationRule`: it measures each
operation, following named and inline fragments with cycle protection, and rejects it
before execution, so no data-store call happens. Introspection is exempt so IDEs
still work. *Trade-off:* depth is a blunt measure. A shallow query with huge lists can
still be expensive. Query cost analysis is the finer tool (see extensions).

**Observability through `extensions`.** `queryStatsPlugin` is an Apollo plugin that
attaches the per-request query log to `extensions.dbQueries`. That turns "it feels
slow" into a number you can assert in tests and watch in a GraphQL IDE. It can be
switched off (`EXPOSE_QUERY_STATS=false`), as a production server would do.

**Layering and configuration.** `data/` knows nothing about GraphQL. `loaders.ts`
knows the store but not the schema. Resolvers only talk to loaders and the
connection from the context. `server.ts` is the composition root, and `main.ts` adds
the HTTP transport. Configuration is parsed and validated once (`config.ts`), so a
typo like `PORT=http` fails at startup instead of later.

## Architecture

```
          HTTP POST /                      (main.ts: startStandaloneServer)
               │
        ┌──────▼───────┐   validation: depthLimit(maxDepth)
        │ ApolloServer │   plugins:    queryStatsPlugin → extensions.dbQueries
        └──────┬───────┘
               │ per request: createContext()
     ┌─────────▼──────────┐
     │ GraphQLContext     │  config · queryLog · db connection · loaders
     └─────────┬──────────┘
   resolvers   │  Query / Mutation / Artist / Album / Track / Review
               ▼
     ┌────────────────────┐   batch + per-request cache
     │ DataLoaders        │   artistById · albumById · albumsByArtistId
     └─────────┬──────────┘   tracksByAlbumId · reviewsByAlbumId
               ▼
     ┌────────────────────┐   async, optional latency, logs each statement
     │ DataStoreConnection│
     └─────────┬──────────┘
               ▼
          DataStore (in-memory tables, seeded)
```

```
schema/schema.graphql      the API contract (SDL)
src/
  config.ts                env → validated Config
  context.ts               per-request context factory
  loaders.ts               DataLoader definitions + key-alignment helpers
  pagination.ts            opaque keyset cursors
  validation.ts            review business rules → UserError[]
  server.ts                ApolloServer composition root
  main.ts                  HTTP entry point
  demo.ts                  N+1 vs DataLoader comparison
  data/                    row types, seed data, in-memory store + query log
  graphql/                 SDL loader, DateTime scalar, depth limit, stats plugin, errors
  resolvers/               Query, Mutation, and object-type field resolvers
test/                      48 Vitest tests (unit + in-process GraphQL operations)
```

## Build, run, test

Requires Node.js 20+.

```bash
npm install
npm test             # 48 tests
npm run coverage     # ~99% line coverage
npm run typecheck
npm run demo         # prints the N+1 comparison above
npm start            # builds, then serves http://localhost:4000/
```

Environment variables:

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `4000` | HTTP port |
| `DATALOADER_BATCHING` | `true` | `false` reproduces the N+1 problem with the same resolver code |
| `MAX_QUERY_DEPTH` | `8` | Deepest selection set accepted |
| `DB_LATENCY_MS` | `0` | Simulated latency per data-store call |
| `MAX_PAGE_SIZE` | `50` | Upper bound for `albums(first:)` |
| `EXPOSE_QUERY_STATS` | `true` | Include `extensions.dbQueries` in responses |

Opening `http://localhost:4000/` in a browser shows Apollo's embedded sandbox.
Try `DATALOADER_BATCHING=false DB_LATENCY_MS=10 npm start` and compare the
`dbQueries.count` on a nested query.

## Example

```bash
curl -s localhost:4000/ -H 'content-type: application/json' \
  -d '{"query":"{ albums(first: 2) { edges { node { title artist { name } } } } }"}'
```

```json
{
  "data": {
    "albums": {
      "edges": [
        { "node": { "title": "Harmattan", "artist": { "name": "Lagos Low End" } } },
        { "node": { "title": "Magnetosphere", "artist": { "name": "Aurora Static" } } }
      ]
    }
  },
  "extensions": {
    "dbQueries": {
      "count": 3,
      "statements": [
        "SELECT * FROM albums ORDER BY release_year DESC, id LIMIT 3",
        "SELECT COUNT(*) FROM albums",
        "SELECT * FROM artists WHERE id IN ('ar4', 'ar1')"
      ]
    }
  }
}
```

A mutation with validation problems returns them as data:

```graphql
mutation {
  addReview(input: { albumId: "missing", rating: 9, body: "", reviewer: "me" }) {
    review { id }
    userErrors { field message code }
  }
}
```

```json
{
  "addReview": {
    "review": null,
    "userErrors": [
      { "field": ["input", "albumId"], "message": "No album with id 'missing'.", "code": "NOT_FOUND" },
      { "field": ["input", "rating"], "message": "Rating must be a whole number from 1 to 5.", "code": "INVALID" },
      { "field": ["input", "body"], "message": "Review body must not be empty.", "code": "INVALID" }
    ]
  }
}
```

## Possible extensions

- Generate resolver and operation types from the SDL with `graphql-codegen`.
- Replace `DataStore` with a PostgreSQL adapter. The loaders' `IN (...)` queries map
  directly onto `= ANY($1)`.
- Query cost analysis (weighting list fields by `first`) on top of the depth limit.
- Persisted queries / an operation allow-list for production clients.
- Skip `COUNT(*)` when `totalCount` isn't selected, by inspecting `info`.
- Subscriptions (`reviewAdded(albumId)`) over WebSockets.
- Authentication in the context, with field-level authorization (e.g. only the author
  may delete a review).
