#!/usr/bin/env bash
# Builds and runs the lab without Maven, using only a JDK and the PostgreSQL JDBC driver jar
# (Debian/Ubuntu: apt install libpostgresql-jdbc-java).
# Usage: ./run.sh matrix        JAR_DIR overrides where the driver jar is looked up.
set -euo pipefail
cd "$(dirname "$0")"
JARS="${JAR_DIR:-/usr/share/java}"
OUT=target/manual/main
rm -rf "$OUT" && mkdir -p "$OUT"
javac -Xlint:all -Werror --release 21 -d "$OUT" $(find src/main/java -name '*.java')
cp -r src/main/resources/. "$OUT"
exec java -cp "$OUT:$JARS/postgresql.jar" dev.omar.isolation.App "$@"
