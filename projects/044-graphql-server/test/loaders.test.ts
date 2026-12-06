import { describe, expect, it } from "vitest";
import { DataStore, QueryLog } from "../src/data/store.js";
import { createLoaders, groupByKey, indexById } from "../src/loaders.js";

function setup(batching: boolean) {
  const log = new QueryLog();
  const loaders = createLoaders(new DataStore().connect(log), { batching });
  return { log, loaders };
}

describe("indexById", () => {
  it("returns results in key order with null for missing keys", () => {
    const rows = [{ id: "b" }, { id: "a" }];
    expect(indexById(["a", "x", "b"], rows)).toEqual([{ id: "a" }, null, { id: "b" }]);
  });
});

describe("groupByKey", () => {
  it("groups rows per key, keeps row order, and gives unmatched keys an empty list", () => {
    const rows = [
      { k: "1", v: 1 },
      { k: "2", v: 2 },
      { k: "1", v: 3 },
    ];
    expect(groupByKey(["2", "3", "1"], rows, (r) => r.k)).toEqual([
      [{ k: "2", v: 2 }],
      [],
      [
        { k: "1", v: 1 },
        { k: "1", v: 3 },
      ],
    ]);
  });
});

describe("createLoaders", () => {
  it("collapses loads made in the same tick into one query", async () => {
    const { log, loaders } = setup(true);
    const artists = await Promise.all(["ar1", "ar2", "ar3", "nope"].map((id) => loaders.artistById.load(id)));

    expect(artists.map((a) => a?.name ?? null)).toEqual([
      "Aurora Static",
      "The Brass Cartographers",
      "Kintsugi Circuit",
      null,
    ]);
    expect(log.statements).toEqual(["SELECT * FROM artists WHERE id IN ('ar1', 'ar2', 'ar3', 'nope')"]);
  });

  it("caches within a request, so repeated keys cost nothing", async () => {
    const { log, loaders } = setup(true);
    await Promise.all([loaders.tracksByAlbumId.load("al1"), loaders.tracksByAlbumId.load("al1")]);
    await loaders.tracksByAlbumId.load("al1");
    expect(log.count).toBe(1);
  });

  it("issues one query per load when batching is off (the N+1 baseline)", async () => {
    const { log, loaders } = setup(false);
    await Promise.all(["al1", "al2", "al3"].map((id) => loaders.reviewsByAlbumId.load(id)));
    await loaders.reviewsByAlbumId.load("al1");
    expect(log.count).toBe(4);
  });

  it("primes albumById from albums loaded by artist", async () => {
    const { log, loaders } = setup(true);
    const albums = await loaders.albumsByArtistId.load("ar2");
    expect(albums.map((a) => a.title)).toEqual(["Maps Without Borders", "Contour Lines"]);

    const album = await loaders.albumById.load("al5");
    expect(album?.title).toBe("Contour Lines");
    expect(log.count).toBe(1);
  });
});
