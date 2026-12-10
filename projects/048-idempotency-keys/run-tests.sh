#!/usr/bin/env bash
# Runs the framework-independent tests (idempotency core + payment domain) without Maven,
# using the JUnit 5 console launcher from a local jar directory (Debian/Ubuntu: apt install junit5).
# The Spring MVC tests under src/test/java/dev/omar/payments/web need Maven: `mvn test`.
# Usage: ./run-tests.sh [jar-dir]
set -euo pipefail
cd "$(dirname "$0")"
JARS="${1:-/usr/share/java}"
JUNIT="$JARS/junit-platform-console-standalone.jar"
OUT="target/manual"
rm -rf "$OUT" && mkdir -p "$OUT/main" "$OUT/test"

javac -Xlint:all -Werror --release 21 -d "$OUT/main" \
  $(find src/main/java/dev/omar/payments/idempotency src/main/java/dev/omar/payments/payment -name '*.java')
javac -Xlint:all -Werror --release 21 -cp "$OUT/main:$JUNIT" -d "$OUT/test" \
  $(find src/test/java -name '*.java' -not -path '*/web/*')
java -jar "$JUNIT" execute -cp "$OUT/main:$OUT/test" --scan-classpath --details=tree --disable-banner
