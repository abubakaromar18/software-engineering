import { createSeed, type Seed } from "./seed.js";
import type { AlbumRow, ArtistRow, Genre, NewReview, ReviewRow, TrackRow } from "./types.js";

/**
 * The "database": in-memory tables plus a log of every statement executed.
 *
 * Each public method is one round trip, so `log` is an honest count of how
 * many queries a GraphQL request caused. Methods take *lists* of keys
 * (`WHERE id IN (...)`) because that's the shape a batching layer needs.
 * In production this class would be replaced by a SQL adapter with the same
 * interface; the resolvers and loaders wouldn't change.
 */
export interface StoreOptions {
  /** Artificial per-call delay, to make round trips visible in timings. */
  readonly latencyMs?: number;
  readonly seed?: Seed;
  /** Clock used for `createdAt`; injectable so tests are deterministic. */
  readonly now?: () => Date;
}

export interface AlbumFilter {
  readonly genre?: Genre | undefined;
}

/** Keyset position: albums sort by (releaseYear DESC, id ASC). */
export interface AlbumPosition {
  readonly releaseYear: number;
  readonly id: string;
}

export class DataStore {
  private readonly artists: ArtistRow[];
  private readonly albums: AlbumRow[];
  private readonly tracks: TrackRow[];
  private readonly reviews: ReviewRow[];
  private readonly latencyMs: number;
  private readonly now: () => Date;
  private nextReviewId: number;

  constructor(options: StoreOptions = {}) {
    const seed = options.seed ?? createSeed();
    this.artists = seed.artists;
    this.albums = seed.albums;
    this.tracks = seed.tracks;
    this.reviews = seed.reviews;
    this.latencyMs = options.latencyMs ?? 0;
    this.now = options.now ?? (() => new Date());
    this.nextReviewId = this.reviews.length + 1;
  }

  /** Returns a connection that records statements into `log`. */
  connect(log: QueryLog): DataStoreConnection {
    return new DataStoreConnection(this, log);
  }

  // The methods below are the raw table access used by DataStoreConnection.
  // They are synchronous and unlogged; callers go through a connection.

  /** @internal */ get delay(): number {
    return this.latencyMs;
  }

  /** @internal */ selectArtists(ids?: readonly string[]): ArtistRow[] {
    const rows = ids ? this.artists.filter((a) => ids.includes(a.id)) : [...this.artists];
    return rows.sort((a, b) => a.name.localeCompare(b.name));
  }

  /** @internal */ selectAlbumsByIds(ids: readonly string[]): AlbumRow[] {
    return this.albums.filter((a) => ids.includes(a.id));
  }

  /** @internal */ selectAlbumsByArtistIds(artistIds: readonly string[]): AlbumRow[] {
    return this.albums
      .filter((a) => artistIds.includes(a.artistId))
      .sort((a, b) => a.releaseYear - b.releaseYear || a.id.localeCompare(b.id));
  }

  /** @internal */ selectAlbumPage(filter: AlbumFilter, after: AlbumPosition | null, limit: number): AlbumRow[] {
    return this.filteredAlbums(filter)
      .filter((a) => after === null || compareAlbumKeys(a, after) > 0)
      .slice(0, limit);
  }

  /** @internal */ countAlbums(filter: AlbumFilter): number {
    return this.filteredAlbums(filter).length;
  }

  /** @internal */ selectTracksByAlbumIds(albumIds: readonly string[]): TrackRow[] {
    return this.tracks
      .filter((t) => albumIds.includes(t.albumId))
      .sort((a, b) => a.number - b.number);
  }

  /** @internal */ selectReviewsByAlbumIds(albumIds: readonly string[]): ReviewRow[] {
    return this.reviews
      .filter((r) => albumIds.includes(r.albumId))
      .sort((a, b) => b.createdAt.getTime() - a.createdAt.getTime() || b.id.localeCompare(a.id));
  }

  /** @internal */ insertReview(input: NewReview): ReviewRow {
    const row: ReviewRow = { ...input, id: `rv${this.nextReviewId++}`, createdAt: this.now() };
    this.reviews.push(row);
    return row;
  }

  /** @internal */ removeReview(id: string): ReviewRow | null {
    const index = this.reviews.findIndex((r) => r.id === id);
    if (index === -1) return null;
    const [removed] = this.reviews.splice(index, 1);
    return removed ?? null;
  }

  private filteredAlbums(filter: AlbumFilter): AlbumRow[] {
    return this.albums
      .filter((a) => filter.genre === undefined || a.genre === filter.genre)
      .sort(compareAlbumKeys);
  }
}

/** Sort order for album pages: newest release first, id as a unique tie-breaker. */
function compareAlbumKeys(a: AlbumPosition, b: AlbumPosition): number {
  return b.releaseYear - a.releaseYear || a.id.localeCompare(b.id);
}

/** Statements executed during one request. */
export class QueryLog {
  private readonly entries: string[] = [];

  record(statement: string): void {
    this.entries.push(statement);
  }

  get count(): number {
    return this.entries.length;
  }

  get statements(): readonly string[] {
    return this.entries;
  }
}

/**
 * A per-request handle on the store. Every call is async (like a real driver),
 * waits the configured latency, and appends a SQL-like description to the log.
 */
export class DataStoreConnection {
  constructor(
    private readonly store: DataStore,
    private readonly log: QueryLog,
  ) {}

  artists(ids?: readonly string[]): Promise<ArtistRow[]> {
    const where = ids ? ` WHERE id IN (${list(ids)})` : "";
    return this.run(`SELECT * FROM artists${where}`, () => this.store.selectArtists(ids));
  }

  albumsByIds(ids: readonly string[]): Promise<AlbumRow[]> {
    return this.run(`SELECT * FROM albums WHERE id IN (${list(ids)})`, () =>
      this.store.selectAlbumsByIds(ids),
    );
  }

  albumsByArtistIds(artistIds: readonly string[]): Promise<AlbumRow[]> {
    return this.run(`SELECT * FROM albums WHERE artist_id IN (${list(artistIds)})`, () =>
      this.store.selectAlbumsByArtistIds(artistIds),
    );
  }

  albumPage(filter: AlbumFilter, after: AlbumPosition | null, limit: number): Promise<AlbumRow[]> {
    const conditions = [
      filter.genre ? `genre = '${filter.genre}'` : null,
      after ? `(release_year, id) after (${after.releaseYear}, '${after.id}')` : null,
    ].filter((c): c is string => c !== null);
    const where = conditions.length ? ` WHERE ${conditions.join(" AND ")}` : "";
    return this.run(
      `SELECT * FROM albums${where} ORDER BY release_year DESC, id LIMIT ${limit}`,
      () => this.store.selectAlbumPage(filter, after, limit),
    );
  }

  countAlbums(filter: AlbumFilter): Promise<number> {
    const where = filter.genre ? ` WHERE genre = '${filter.genre}'` : "";
    return this.run(`SELECT COUNT(*) FROM albums${where}`, () => this.store.countAlbums(filter));
  }

  tracksByAlbumIds(albumIds: readonly string[]): Promise<TrackRow[]> {
    return this.run(`SELECT * FROM tracks WHERE album_id IN (${list(albumIds)})`, () =>
      this.store.selectTracksByAlbumIds(albumIds),
    );
  }

  reviewsByAlbumIds(albumIds: readonly string[]): Promise<ReviewRow[]> {
    return this.run(`SELECT * FROM reviews WHERE album_id IN (${list(albumIds)})`, () =>
      this.store.selectReviewsByAlbumIds(albumIds),
    );
  }

  insertReview(input: NewReview): Promise<ReviewRow> {
    return this.run("INSERT INTO reviews (...) VALUES (...)", () => this.store.insertReview(input));
  }

  deleteReview(id: string): Promise<ReviewRow | null> {
    return this.run(`DELETE FROM reviews WHERE id = '${id}'`, () => this.store.removeReview(id));
  }

  private async run<T>(statement: string, query: () => T): Promise<T> {
    this.log.record(statement);
    if (this.store.delay > 0) {
      await new Promise((resolve) => setTimeout(resolve, this.store.delay));
    }
    return query();
  }
}

/** Renders keys for the log only; the in-memory store never parses SQL. */
function list(ids: readonly string[]): string {
  return ids.map((id) => `'${id}'`).join(", ");
}
