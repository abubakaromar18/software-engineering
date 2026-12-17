#!/usr/bin/env bash
# Starts a throwaway PostgreSQL server from locally installed binaries, runs a command with LAB_DB_*
# pointing at it, and removes it again. No Docker needed, and no existing server is touched.
# Usage: scripts/with-temp-postgres.sh ./run-tests.sh
set -euo pipefail
(( $# > 0 )) || { echo "usage: $0 command [args...]" >&2; exit 2; }

BIN="${PG_BIN:-$(ls -d /usr/lib/postgresql/*/bin 2>/dev/null | sort -V | tail -1)}"
[[ -x "$BIN/initdb" ]] || { echo "initdb not found; set PG_BIN to the PostgreSQL bin directory" >&2; exit 1; }

PORT="${LAB_PG_PORT:-54329}"
DIR="$(mktemp -d)"
# PostgreSQL refuses to run as root, so drop to the postgres account when needed.
AS=()
if (( EUID == 0 )); then
  chown postgres "$DIR"
  AS=(runuser -u postgres --)
fi
stop() {
  "${AS[@]}" "$BIN/pg_ctl" -D "$DIR/data" -m immediate stop >/dev/null 2>&1 || true
  rm -rf "$DIR"
}
trap stop EXIT

# Run from the data directory: the postgres account may not be able to read the current one.
in_dir() { (cd "$DIR" && "${AS[@]}" "$@"); }
in_dir "$BIN/initdb" -D "$DIR/data" -U lab --auth=trust >/dev/null
in_dir "$BIN/pg_ctl" -D "$DIR/data" -w -l "$DIR/log" \
  -o "-p $PORT -k $DIR -c listen_addresses=127.0.0.1" start >/dev/null \
  || { cat "$DIR/log" >&2; exit 1; }
in_dir "$BIN/createdb" -h 127.0.0.1 -p "$PORT" -U lab lab

LAB_DB_URL="jdbc:postgresql://127.0.0.1:$PORT/lab" LAB_DB_USER=lab LAB_DB_PASSWORD=unused "$@"
