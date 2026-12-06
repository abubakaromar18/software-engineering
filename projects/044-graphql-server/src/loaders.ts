import DataLoader from "dataloader";
import type { DataStoreConnection } from "./data/store.js";
import type { AlbumRow, ArtistRow, ReviewRow, TrackRow } from "./data/types.js";

/**
 * Per-request DataLoaders.
 *
 * GraphQL resolves fields one parent at a time, so `albums { artist { name } }`
 * naively calls "load artist" once per album: 1 query for the list + N for
 * the children. A DataLoader collects every `load(key)` made in the same tick
 * of the event loop and hands the whole key list to one batch function, which
 * issues a single `WHERE id IN (...)` query. It also memoises results for the
 * rest of the request, so asking for the same artist twice costs nothing.
 *
 * Loaders are created per request on purpose: the cache must not outlive the
 * request (stale data, memory growth) or leak data between users.
 */
export interface Loaders {
  readonly artistById: DataLoader<string, ArtistRow | null>;
  readonly albumById: DataLoader<string, AlbumRow | null>;
  readonly albumsByArtistId: DataLoader<string, AlbumRow[]>;
  readonly tracksByAlbumId: DataLoader<string, TrackRow[]>;
  readonly reviewsByAlbumId: DataLoader<string, ReviewRow[]>;
}

export interface LoaderOptions {
  /**
   * false turns off batching *and* caching, so every `load` becomes its own
   * query. Resolver code is identical either way, which makes this a fair
   * before/after comparison.
   */
  readonly batching: boolean;
}

export function createLoaders(db: DataStoreConnection, { batching }: LoaderOptions): Loaders {
  const options = { batch: batching, cache: batching };
  const albumById = new DataLoader<string, AlbumRow | null>(
    async (ids) => indexById(ids, await db.albumsByIds(ids)),
    options,
  );
  return {
    artistById: new DataLoader(
      async (ids) => indexById(ids, await db.artists(ids)),
      options,
    ),
    albumById,
    albumsByArtistId: new DataLoader(async (ids) => {
      const rows = await db.albumsByArtistIds(ids);
      // Cross-loader priming: these rows also answer future `albumById` loads
      // (e.g. `review.album`), saving a query later in the same request.
      for (const row of rows) albumById.prime(row.id, row);
      return groupByKey(ids, rows, (a) => a.artistId);
    }, options),
    tracksByAlbumId: new DataLoader(
      async (ids) => groupByKey(ids, await db.tracksByAlbumIds(ids), (t) => t.albumId),
      options,
    ),
    reviewsByAlbumId: new DataLoader(
      async (ids) => groupByKey(ids, await db.reviewsByAlbumIds(ids), (r) => r.albumId),
      options,
    ),
  };
}

/**
 * DataLoader's contract: the batch function returns one result per key, in
 * key order. A database returns rows in whatever order it likes and omits
 * missing ids, so results are re-aligned here (missing → null).
 */
export function indexById<T extends { readonly id: string }>(
  keys: readonly string[],
  rows: readonly T[],
): (T | null)[] {
  const byId = new Map(rows.map((row) => [row.id, row]));
  return keys.map((key) => byId.get(key) ?? null);
}

/**
 * One-to-many version of `indexById`: each key gets the (possibly empty) list
 * of rows whose foreign key matches it. Row order from the query is kept.
 */
export function groupByKey<T>(
  keys: readonly string[],
  rows: readonly T[],
  keyOf: (row: T) => string,
): T[][] {
  const groups = new Map<string, T[]>(keys.map((key) => [key, []]));
  for (const row of rows) {
    groups.get(keyOf(row))?.push(row);
  }
  return keys.map((key) => groups.get(key) ?? []);
}
