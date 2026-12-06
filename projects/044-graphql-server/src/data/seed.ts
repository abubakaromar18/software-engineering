import type { AlbumRow, ArtistRow, Genre, ReviewRow, TrackRow } from "./types.js";

/**
 * Deterministic sample catalog (fictional artists). Tracks are generated from
 * a small table so the fixture stays readable while still giving each album
 * enough children to make N+1 behaviour obvious.
 */
export interface Seed {
  readonly artists: ArtistRow[];
  readonly albums: AlbumRow[];
  readonly tracks: TrackRow[];
  readonly reviews: ReviewRow[];
}

const artists: ArtistRow[] = [
  { id: "ar1", name: "Aurora Static", country: "NO" },
  { id: "ar2", name: "The Brass Cartographers", country: "US" },
  { id: "ar3", name: "Kintsugi Circuit", country: "JP" },
  { id: "ar4", name: "Lagos Low End", country: "NG" },
  { id: "ar5", name: "Quartet No. 9", country: "AT" },
];

// [id, artistId, title, genre, releaseYear, trackCount]
const albumTable: ReadonlyArray<readonly [string, string, string, Genre, number, number]> = [
  ["al1", "ar1", "Northern Interference", "ELECTRONIC", 2016, 8],
  ["al2", "ar1", "Polar Night Signals", "ELECTRONIC", 2019, 10],
  ["al3", "ar1", "Magnetosphere", "ELECTRONIC", 2023, 9],
  ["al4", "ar2", "Maps Without Borders", "JAZZ", 2012, 7],
  ["al5", "ar2", "Contour Lines", "JAZZ", 2018, 6],
  ["al6", "ar3", "Gold in the Cracks", "ROCK", 2015, 11],
  ["al7", "ar3", "Repair Culture", "ROCK", 2021, 10],
  ["al8", "ar4", "Third Mainland", "HIP_HOP", 2017, 14],
  ["al9", "ar4", "Danfo Diaries", "HIP_HOP", 2020, 12],
  ["al10", "ar4", "Harmattan", "HIP_HOP", 2024, 13],
  ["al11", "ar5", "Variations on Silence", "CLASSICAL", 2010, 5],
  ["al12", "ar5", "The Ninth Room", "CLASSICAL", 2022, 6],
];

const albums: AlbumRow[] = albumTable.map(([id, artistId, title, genre, releaseYear]) => ({
  id,
  artistId,
  title,
  genre,
  releaseYear,
}));

const tracks: TrackRow[] = albumTable.flatMap(([albumId, , title, , year, count]) =>
  Array.from({ length: count }, (_, i) => ({
    id: `${albumId}-t${i + 1}`,
    albumId,
    number: i + 1,
    title: `${title} (Part ${i + 1})`,
    // Deterministic 2:00–6:59 spread so durations differ between tracks.
    durationSeconds: 120 + ((year * 37 + (i + 1) * 101) % 300),
  })),
);

// [albumId, rating, reviewer, body, ISO date]
const reviewTable: ReadonlyArray<readonly [string, number, string, string, string]> = [
  ["al1", 5, "nightowl", "Glacial synths that never get cold.", "2024-01-10"],
  ["al1", 4, "bassface", "Great textures, slightly long.", "2024-02-02"],
  ["al2", 4, "nightowl", "A darker, tighter follow-up.", "2024-03-14"],
  ["al3", 5, "modular_mo", "Their best production by far.", "2024-05-21"],
  ["al3", 3, "bassface", "Pretty, but plays it safe.", "2024-06-01"],
  ["al4", 5, "swingtime", "The horn arrangements are a joy.", "2023-11-11"],
  ["al5", 4, "swingtime", "Quieter and more reflective.", "2024-01-30"],
  ["al6", 4, "riffraff", "Huge guitars and surprisingly tender lyrics.", "2023-09-09"],
  ["al7", 5, "riffraff", "Every track earns its place.", "2024-04-04"],
  ["al7", 4, "modular_mo", "Rock record with electronic DNA.", "2024-04-18"],
  ["al8", 5, "lagosfm", "A city portrait in fourteen tracks.", "2023-07-07"],
  ["al9", 4, "lagosfm", "Storytelling over warm, dusty beats.", "2024-02-20"],
  ["al10", 5, "bassface", "Sub-bass you feel in your chest.", "2024-08-15"],
  ["al11", 3, "cellist42", "Beautiful but very sparse.", "2023-12-24"],
  ["al12", 5, "cellist42", "The slow movement is breathtaking.", "2024-03-03"],
];

const reviews: ReviewRow[] = reviewTable.map(([albumId, rating, reviewer, body, date], i) => ({
  id: `rv${i + 1}`,
  albumId,
  rating,
  reviewer,
  body,
  createdAt: new Date(`${date}T12:00:00.000Z`),
}));

/** Returns a fresh copy so every store (and every test) starts from the same state. */
export function createSeed(): Seed {
  return {
    artists: artists.map((a) => ({ ...a })),
    albums: albums.map((a) => ({ ...a })),
    tracks: tracks.map((t) => ({ ...t })),
    reviews: reviews.map((r) => ({ ...r, createdAt: new Date(r.createdAt) })),
  };
}
