/**
 * Row shapes as the data store holds them. Resolvers receive these as their
 * `parent` value. Relations are foreign-key ids, not nested objects: turning
 * ids into objects is exactly the work the DataLoaders batch.
 */
export type Genre = "ROCK" | "JAZZ" | "ELECTRONIC" | "HIP_HOP" | "CLASSICAL";

export interface ArtistRow {
  readonly id: string;
  readonly name: string;
  readonly country: string;
}

export interface AlbumRow {
  readonly id: string;
  readonly artistId: string;
  readonly title: string;
  readonly genre: Genre;
  readonly releaseYear: number;
}

export interface TrackRow {
  readonly id: string;
  readonly albumId: string;
  readonly number: number;
  readonly title: string;
  readonly durationSeconds: number;
}

export interface ReviewRow {
  readonly id: string;
  readonly albumId: string;
  readonly rating: number;
  readonly body: string;
  readonly reviewer: string;
  readonly createdAt: Date;
}

export interface NewReview {
  readonly albumId: string;
  readonly rating: number;
  readonly body: string;
  readonly reviewer: string;
}
