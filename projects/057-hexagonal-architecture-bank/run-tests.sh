#!/usr/bin/env bash
# Compiles and runs every test without Maven (Debian/Ubuntu: apt install junit5 libh2-java).
# JAR_DIR overrides where the jars are looked up; DETAILS=flat|tree|verbose changes the report.
set -euo pipefail
cd "$(dirname "$0")"
JARS="${JAR_DIR:-/usr/share/java}"
JUNIT="$JARS/junit-platform-console-standalone.jar"
OUT=target/manual-test
rm -rf "$OUT" && mkdir -p "$OUT/main" "$OUT/test"
javac -Xlint:all -Werror --release 21 -d "$OUT/main" $(find src/main/java -name '*.java')
cp -r src/main/resources/. "$OUT/main"
javac -Xlint:all -Werror --release 21 -cp "$OUT/main:$JUNIT" -d "$OUT/test" $(find src/test/java -name '*.java')
java -jar "$JUNIT" execute -cp "$OUT/main:$OUT/test:$JARS/h2.jar" \
  --scan-classpath "$OUT/test" --details="${DETAILS:-tree}" --disable-banner
