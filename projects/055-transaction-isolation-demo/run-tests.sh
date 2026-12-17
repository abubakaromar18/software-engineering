#!/usr/bin/env bash
# Compiles and runs every test without Maven (Debian/Ubuntu: apt install junit5 libpostgresql-jdbc-java).
# Needs a PostgreSQL server: set LAB_DB_*, or run it through scripts/with-temp-postgres.sh.
set -euo pipefail
cd "$(dirname "$0")"
JARS="${JAR_DIR:-/usr/share/java}"
JUNIT="$JARS/junit-platform-console-standalone.jar"
OUT=target/manual-test
rm -rf "$OUT" && mkdir -p "$OUT/main" "$OUT/test"
javac -Xlint:all -Werror --release 21 -d "$OUT/main" $(find src/main/java -name '*.java')
cp -r src/main/resources/. "$OUT/main"
javac -Xlint:all -Werror --release 21 -cp "$OUT/main:$JUNIT" -d "$OUT/test" $(find src/test/java -name '*.java')
java -jar "$JUNIT" execute -cp "$OUT/main:$OUT/test:$JARS/postgresql.jar" \
  --scan-classpath "$OUT/test" --details="${DETAILS:-tree}" --disable-banner
