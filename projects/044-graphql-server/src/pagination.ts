import type { AlbumPosition } from "./data/store.js";

/**
 * Opaque cursors for the `albums` connection.
 *
 * A cursor encodes the sort key of the last item on a page (keyset
 * pagination), so the next page is "everything after this key". Unlike an
 * offset it stays correct when albums are added or removed between pages.
 * It is base64url so clients treat it as an opaque token and don't build
 * their own.
 */
const PREFIX = "album:";

export function encodeCursor(position: AlbumPosition): string {
  return Buffer.from(`${PREFIX}${position.releaseYear}:${position.id}`, "utf8").toString("base64url");
}

/** Returns null for anything that isn't a cursor this server issued. */
export function decodeCursor(cursor: string): AlbumPosition | null {
  const decoded = Buffer.from(cursor, "base64url").toString("utf8");
  if (!decoded.startsWith(PREFIX)) return null;
  const match = /^(\d{1,4}):([\w-]+)$/.exec(decoded.slice(PREFIX.length));
  if (!match?.[1] || !match[2]) return null;
  return { releaseYear: Number(match[1]), id: match[2] };
}
