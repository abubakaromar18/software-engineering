#!/usr/bin/env bash
# Builds and runs the bank without Maven. Drivers are picked up from JAR_DIR if present
# (Debian/Ubuntu: apt install libh2-java libpostgresql-jdbc-java).
# Usage: ./run.sh --mode=cli --persistence=jdbc
set -euo pipefail
cd "$(dirname "$0")"
JARS="${JAR_DIR:-/usr/share/java}"
OUT=target/manual/main
rm -rf "$OUT" && mkdir -p "$OUT"
javac -Xlint:all -Werror --release 21 -d "$OUT" $(find src/main/java -name '*.java')
cp -r src/main/resources/. "$OUT"
CP="$OUT"
for jar in h2.jar postgresql.jar; do
  [[ -f "$JARS/$jar" ]] && CP="$CP:$JARS/$jar"
done
exec java -cp "$CP" dev.omar.bank.config.Main "$@"
