import { GraphQLError } from "graphql";
import type { AlbumRow, ArtistRow, ReviewRow, TrackRow } from "../data/types.js";
import type { NoArgs, Resolver } from "./types.js";

/**
 * Field resolvers for object types. Each relation goes through a DataLoader,
 * so resolving the same field on many parents collapses into one query per
 * relation per level of the query, however many parents there are.
 */

/** A dangling foreign key is a server bug, not a client error: fail loudly. */
function required<T>(value: T | null, what: string): T {
  if (value === null) throw new GraphQLError(`Data integrity error: ${what} not found`);
  return value;
}

export const Artist = {
  albums: ((artist, _, { loaders }) =>
    loaders.albumsByArtistId.load(artist.id)) satisfies Resolver<ArtistRow, NoArgs, AlbumRow[]>,

  albumCount: (async (artist, _, { loaders }) =>
    (await loaders.albumsByArtistId.load(artist.id)).length) satisfies Resolver<ArtistRow, NoArgs, number>,
};

export const Album = {
  artist: (async (album, _, { loaders }) =>
    required(await loaders.artistById.load(album.artistId), `artist ${album.artistId}`)) satisfies Resolver<
    AlbumRow,
    NoArgs,
    ArtistRow
  >,

  tracks: ((album, _, { loaders }) =>
    loaders.tracksByAlbumId.load(album.id)) satisfies Resolver<AlbumRow, NoArgs, TrackRow[]>,

  // Derived fields reuse the same loader as `tracks`/`reviews`: when a query
  // asks for both, the cache means the data is fetched once.
  durationSeconds: (async (album, _, { loaders }) => {
    const tracks = await loaders.tracksByAlbumId.load(album.id);
    return tracks.reduce((total, track) => total + track.durationSeconds, 0);
  }) satisfies Resolver<AlbumRow, NoArgs, number>,

  reviews: ((album, _, { loaders }) =>
    loaders.reviewsByAlbumId.load(album.id)) satisfies Resolver<AlbumRow, NoArgs, ReviewRow[]>,

  averageRating: (async (album, _, { loaders }) => {
    const reviews = await loaders.reviewsByAlbumId.load(album.id);
    if (reviews.length === 0) return null;
    const mean = reviews.reduce((sum, r) => sum + r.rating, 0) / reviews.length;
    return Math.round(mean * 100) / 100;
  }) satisfies Resolver<AlbumRow, NoArgs, number | null>,
};

export const Track = {
  album: (async (track, _, { loaders }) =>
    required(await loaders.albumById.load(track.albumId), `album ${track.albumId}`)) satisfies Resolver<
    TrackRow,
    NoArgs,
    AlbumRow
  >,
};

export const Review = {
  album: (async (review, _, { loaders }) =>
    required(await loaders.albumById.load(review.albumId), `album ${review.albumId}`)) satisfies Resolver<
    ReviewRow,
    NoArgs,
    AlbumRow
  >,
};
