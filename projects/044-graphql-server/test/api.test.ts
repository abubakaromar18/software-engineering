import { describe, expect, it } from "vitest";
import { makeHarness } from "./helpers.js";

const NESTED = /* GraphQL */ `
  {
    artists {
      name
      albums {
        title
        averageRating
        tracks { title }
        reviews { reviewer album { title } }
      }
    }
  }
`;

describe("queries", () => {
  it("resolves an album with its relations and derived fields", async () => {
    const { exec } = makeHarness();
    const { data, errors } = await exec(`{
      album(id: "al1") {
        title genre releaseYear durationSeconds averageRating
        artist { name country albumCount }
        tracks { number title }
        reviews { rating reviewer createdAt }
      }
    }`);

    expect(errors).toBeUndefined();
    const album = data?.album as Record<string, any>;
    expect(album).toMatchObject({
      title: "Northern Interference",
      genre: "ELECTRONIC",
      releaseYear: 2016,
      averageRating: 4.5,
      artist: { name: "Aurora Static", country: "NO", albumCount: 3 },
    });
    expect(album.tracks).toHaveLength(8);
    expect(album.tracks[0]).toEqual({ number: 1, title: "Northern Interference (Part 1)" });
    expect(album.durationSeconds).toBeGreaterThan(8 * 120);
    // Newest review first, timestamps serialized by the DateTime scalar.
    expect(album.reviews).toEqual([
      { rating: 4, reviewer: "bassface", createdAt: "2024-02-02T12:00:00.000Z" },
      { rating: 5, reviewer: "nightowl", createdAt: "2024-01-10T12:00:00.000Z" },
    ]);
  });

  it("returns null for unknown ids rather than an error", async () => {
    const { exec } = makeHarness();
    const { data, errors } = await exec(`{ album(id: "nope") { title } artist(id: "nope") { name } }`);
    expect(errors).toBeUndefined();
    expect(data).toEqual({ album: null, artist: null });
  });

  it("lists artists by name", async () => {
    const { exec } = makeHarness();
    const { data } = await exec("{ artists { name } }");
    expect((data?.artists as { name: string }[]).map((a) => a.name)).toEqual([
      "Aurora Static",
      "Kintsugi Circuit",
      "Lagos Low End",
      "Quartet No. 9",
      "The Brass Cartographers",
    ]);
  });
});

describe("albums connection", () => {
  const PAGE = `query Page($first: Int, $after: String, $genre: Genre) {
    albums(first: $first, after: $after, genre: $genre) {
      totalCount
      edges { cursor node { id releaseYear } }
      pageInfo { hasNextPage endCursor }
    }
  }`;

  type Page = {
    totalCount: number;
    edges: { cursor: string; node: { id: string; releaseYear: number } }[];
    pageInfo: { hasNextPage: boolean; endCursor: string | null };
  };

  it("walks every page in order without gaps or duplicates", async () => {
    const { exec } = makeHarness();
    const seen: string[] = [];
    let after: string | null = null;
    let pages = 0;
    for (;;) {
      const { data, errors } = await exec(PAGE, { first: 5, after });
      expect(errors).toBeUndefined();
      const page = data?.albums as Page;
      expect(page.totalCount).toBe(12);
      seen.push(...page.edges.map((e) => e.node.id));
      pages++;
      if (!page.pageInfo.hasNextPage) break;
      after = page.pageInfo.endCursor;
    }
    expect(pages).toBe(3);
    expect(seen).toEqual(["al10", "al3", "al12", "al7", "al9", "al2", "al5", "al8", "al1", "al6", "al4", "al11"]);
  });

  it("stays stable when a new album sorts before the cursor", async () => {
    const { exec, store } = makeHarness();
    const first = (await exec(PAGE, { first: 2 })).data?.albums as Page;
    // Simulate a concurrent insert that would shift an offset-based page.
    (store as unknown as { albums: object[] }).albums.push({
      id: "al99", artistId: "ar1", title: "Surprise", genre: "ROCK", releaseYear: 2026,
    });
    const second = (await exec(PAGE, { first: 2, after: first.pageInfo.endCursor })).data?.albums as Page;
    expect(second.edges.map((e) => e.node.id)).toEqual(["al12", "al7"]);
  });

  it("filters by genre", async () => {
    const { exec } = makeHarness();
    const page = (await exec(PAGE, { first: 10, genre: "HIP_HOP" })).data?.albums as Page;
    expect(page.totalCount).toBe(3);
    expect(page.edges.map((e) => e.node.id)).toEqual(["al10", "al9", "al8"]);
    expect(page.pageInfo).toEqual({ hasNextPage: false, endCursor: page.edges[2]?.cursor });
  });

  it("handles an empty page", async () => {
    const { exec } = makeHarness();
    const page = (await exec(PAGE, { first: 0 })).data?.albums as Page;
    expect(page.edges).toEqual([]);
    expect(page.pageInfo).toEqual({ hasNextPage: true, endCursor: null });
  });

  it.each([
    [{ first: 51 }, "first"],
    [{ first: -1 }, "first"],
    [{ first: 5, after: "bm90LWEtY3Vyc29y" }, "after"],
  ])("rejects bad arguments %j with BAD_USER_INPUT", async (variables, argument) => {
    const { exec } = makeHarness();
    const { data, errors } = await exec(PAGE, variables);
    expect(data).toBeNull();
    expect(errors?.[0]?.extensions).toMatchObject({ code: "BAD_USER_INPUT", argument });
  });
});

describe("N+1 and DataLoader batching", () => {
  it("uses one query per relation level with batching on", async () => {
    const { exec } = makeHarness({ batching: true });
    const { errors, context } = await exec(NESTED);
    expect(errors).toBeUndefined();
    expect(context.queryLog.statements).toEqual([
      "SELECT * FROM artists",
      expect.stringMatching(/^SELECT \* FROM albums WHERE artist_id IN/),
      expect.stringMatching(/^SELECT \* FROM reviews WHERE album_id IN/),
      expect.stringMatching(/^SELECT \* FROM tracks WHERE album_id IN/),
    ]);
  });

  it("degrades to one query per parent with batching off", async () => {
    const { exec } = makeHarness({ batching: false });
    const { errors, context } = await exec(NESTED);
    expect(errors).toBeUndefined();
    // 1 artists + 5 album lists + 12 × (averageRating, tracks, reviews) + 15 review→album lookups
    expect(context.queryLog.count).toBe(1 + 5 + 12 * 3 + 15);
  });

  it("returns identical data either way", async () => {
    const batched = await makeHarness({ batching: true }).exec(NESTED);
    const naive = await makeHarness({ batching: false }).exec(NESTED);
    expect(batched.data).toEqual(naive.data);
  });

  it("does not grow with page size: the albums connection is constant-cost", async () => {
    const { exec } = makeHarness();
    const query = `query($first: Int) { albums(first: $first) { edges { node { artist { name } tracks { title } } } } }`;
    const small = await exec(query, { first: 2 });
    const large = await exec(query, { first: 12 });
    expect(small.context.queryLog.count).toBe(4); // page + count + artists + tracks
    expect(large.context.queryLog.count).toBe(4);
  });

  it("reports query stats in response extensions", async () => {
    const { exec } = makeHarness();
    const { extensions } = await exec("{ artists { name } }");
    expect(extensions?.dbQueries).toEqual({ count: 1, statements: ["SELECT * FROM artists"] });
  });

  it("omits query stats when disabled", async () => {
    const { exec } = makeHarness({ exposeQueryStats: false });
    const { extensions } = await exec("{ artists { name } }");
    expect(extensions?.dbQueries).toBeUndefined();
  });
});

describe("mutations", () => {
  const ADD = `mutation Add($input: AddReviewInput!) {
    addReview(input: $input) {
      review { id rating body reviewer createdAt album { title averageRating } }
      userErrors { field message code }
    }
  }`;

  it("adds a review, and fields in the payload see the new data", async () => {
    const { exec } = makeHarness();
    const { data, errors } = await exec(ADD, {
      input: { albumId: "al11", rating: 5, body: "  Grew on me.  ", reviewer: "cellist42" },
    });
    expect(errors).toBeUndefined();
    expect(data?.addReview).toEqual({
      review: {
        id: "rv16",
        rating: 5,
        body: "Grew on me.",
        reviewer: "cellist42",
        createdAt: "2026-06-01T09:30:00.000Z",
        // (3 + 5) / 2: the loader cache was cleared, so the new review counts.
        album: { title: "Variations on Silence", averageRating: 4 },
      },
      userErrors: [],
    });
  });

  it("persists across requests", async () => {
    const { exec } = makeHarness();
    await exec(ADD, { input: { albumId: "al5", rating: 2, body: "Too quiet.", reviewer: "riffraff" } });
    const { data } = await exec(`{ album(id: "al5") { reviews { reviewer } averageRating } }`);
    expect(data?.album).toEqual({
      reviews: [{ reviewer: "riffraff" }, { reviewer: "swingtime" }],
      averageRating: 3,
    });
  });

  it("returns validation problems as userErrors, without writing", async () => {
    const { exec } = makeHarness();
    const { data, errors } = await exec(ADD, {
      input: { albumId: "missing", rating: 0, body: "", reviewer: "x" },
    });
    expect(errors).toBeUndefined();
    const payload = data?.addReview as { review: unknown; userErrors: { field: string[]; code: string }[] };
    expect(payload.review).toBeNull();
    expect(payload.userErrors.map((e) => [e.field.join("."), e.code])).toEqual([
      ["input.albumId", "NOT_FOUND"],
      ["input.rating", "INVALID"],
      ["input.body", "INVALID"],
    ]);
  });

  it("rejects schema violations before any resolver runs", async () => {
    const { exec } = makeHarness();
    const { errors, context } = await exec(ADD, { input: { albumId: "al1", rating: "five" } });
    expect(errors?.[0]?.extensions?.code).toBe("BAD_USER_INPUT");
    expect(context.queryLog.count).toBe(0);
  });

  it("deletes a review and reports unknown ids", async () => {
    const { exec } = makeHarness();
    const DELETE = `mutation($id: ID!) { deleteReview(id: $id) { deletedId userErrors { field code } } }`;

    expect((await exec(DELETE, { id: "rv1" })).data?.deleteReview).toEqual({ deletedId: "rv1", userErrors: [] });
    expect((await exec(DELETE, { id: "rv1" })).data?.deleteReview).toEqual({
      deletedId: null,
      userErrors: [{ field: ["id"], code: "NOT_FOUND" }],
    });
    const { data } = await exec(`{ album(id: "al1") { averageRating } }`);
    expect(data?.album).toEqual({ averageRating: 4 });
  });
});

describe("query depth limit", () => {
  it("rejects cyclic queries that exceed the limit without touching the store", async () => {
    const { exec } = makeHarness({ maxQueryDepth: 4 });
    const { data, errors, context } = await exec(
      "{ artists { albums { artist { albums { title } } } } }",
    );
    expect(data).toBeUndefined();
    expect(errors?.[0]?.extensions).toMatchObject({ code: "GRAPHQL_VALIDATION_FAILED", depth: 5, maxDepth: 4 });
    expect(context.queryLog.count).toBe(0);
  });
});
