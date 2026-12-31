#!/usr/bin/env bash
# Compiles the main sources with plain javac and runs a demo. No Maven or network needed.
# Usage: ./run-demo.sh transfer [transfersPerThread]
#        ./run-demo.sh philosophers [count] [mealsEach]
set -euo pipefail
cd "$(dirname "$0")"
OUT="target/manual/main"
rm -rf "$OUT" && mkdir -p "$OUT"
javac -Xlint:all -Werror --release 21 -d "$OUT" $(find src/main/java -name '*.java')
exec java -cp "$OUT" dev.omar.deadlock.demo.Main "$@"
