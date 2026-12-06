import type { AlbumRow, ArtistRow, Genre } from "../data/types.js";
import { badUserInput } from "../graphql/errors.js";
import { decodeCursor, encodeCursor } from "../pagination.js";
import type { NoArgs, Resolver } from "./types.js";

export interface AlbumConnection {
  edges: { cursor: string; node: AlbumRow }[];
  pageInfo: { hasNextPage: boolean; endCursor: string | null };
  totalCount: number;
}

export interface AlbumsArgs {
  first: number;
  after?: string | null;
  genre?: Genre | null;
}

const artist: Resolver<unknown, { id: string }, ArtistRow | null> = (_, { id }, { loaders }) =>
  loaders.artistById.load(id);

const artists: Resolver<unknown, NoArgs, ArtistRow[]> = async (_, __, { db, loaders }) => {
  const rows = await db.artists();
  // Seed the cache so a later `album.artist` for these ids costs no query.
  for (const row of rows) loaders.artistById.prime(row.id, row);
  return rows;
};

const album: Resolver<unknown, { id: string }, AlbumRow | null> = (_, { id }, { loaders }) =>
  loaders.albumById.load(id);

const albums: Resolver<unknown, AlbumsArgs, AlbumConnection> = async (
  _,
  { first, after, genre },
  { db, loaders, config },
) => {
  if (!Number.isInteger(first) || first < 0 || first > config.maxPageSize) {
    throw badUserInput(`'first' must be between 0 and ${config.maxPageSize}.`, "first");
  }
  const position = after ? decodeCursor(after) : null;
  if (after && position === null) {
    throw badUserInput("'after' is not a valid cursor.", "after");
  }

  const filter = { genre: genre ?? undefined };
  // Fetch one extra row to learn whether another page exists without a second query.
  const [rows, totalCount] = await Promise.all([
    db.albumPage(filter, position, first + 1),
    db.countAlbums(filter),
  ]);
  const page = rows.slice(0, first);
  for (const row of page) loaders.albumById.prime(row.id, row);

  const edges = page.map((node) => ({ cursor: encodeCursor(node), node }));
  return {
    edges,
    pageInfo: { hasNextPage: rows.length > first, endCursor: edges.at(-1)?.cursor ?? null },
    totalCount,
  };
};

export const Query = { artist, artists, album, albums };
