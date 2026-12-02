#!/usr/bin/env bash
# End-to-end checks of the huff CLI: round trips through files and pipes,
# exit codes, overwrite protection and cleanup on failure.
# Usage: tests/cli_test.sh path/to/huff
set -u

HUFF=${1:?usage: cli_test.sh HUFF_BINARY}
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
pass=0 fail=0

check() {   # check DESCRIPTION COMMAND...
    local desc=$1; shift
    if "$@"; then
        pass=$((pass + 1)); echo "  ok    $desc"
    else
        fail=$((fail + 1)); echo "  FAIL  $desc"
    fi
}

echo "cli: $HUFF"

# Test corpus: source code, random bytes, an empty file.
cat "$(dirname "$0")"/../src/*.c > "$TMP/text"
head -c 50000 /dev/urandom > "$TMP/random"
: > "$TMP/empty"

for f in text random empty; do
    "$HUFF" compress "$TMP/$f" "$TMP/$f.huf"
    "$HUFF" decompress "$TMP/$f.huf" "$TMP/$f.out"
    check "file round trip: $f" cmp -s "$TMP/$f" "$TMP/$f.out"
done

check "text actually shrinks" \
    test "$(wc -c < "$TMP/text.huf")" -lt $(( $(wc -c < "$TMP/text") * 7 / 10 ))

# Pipes: compress must spool unseekable stdin to a temp file.
cat "$TMP/text" | "$HUFF" c | "$HUFF" d > "$TMP/piped"
check "pipe round trip (c | d)" cmp -s "$TMP/text" "$TMP/piped"
"$HUFF" c - "$TMP/dash.huf" < "$TMP/text"
check "'-' means stdin" cmp -s "$TMP/dash.huf" "$TMP/text.huf"

out=$("$HUFF" compress -v "$TMP/text" "$TMP/v.huf" 2>&1)
check "-v reports statistics" grep -q "bits/symbol" <<<"$out"

"$HUFF" compress "$TMP/text" "$TMP/text.huf" 2>/dev/null
check "refuses to overwrite without -f" test $? -eq 1
"$HUFF" compress -f "$TMP/random" "$TMP/text.huf"
check "-f overwrites" test $? -eq 0

out=$("$HUFF" codes "$TMP/text")
check "codes lists the space character" grep -q "' '" <<<"$out"

# Corruption: flip a byte in the payload; output file must not survive.
cp "$TMP/random.huf" "$TMP/bad.huf"
printf '\xff' | dd of="$TMP/bad.huf" bs=1 seek=600 conv=notrunc status=none
"$HUFF" decompress "$TMP/bad.huf" "$TMP/bad.out" 2>"$TMP/err"
check "corrupt input exits 1" test $? -eq 1
check "corrupt input reported" grep -qE "corrupt|checksum" "$TMP/err"
check "partial output removed" test ! -e "$TMP/bad.out"

"$HUFF" decompress "$TMP/text" "$TMP/notahuf" 2>/dev/null
check "non-huff input exits 1" test $? -eq 1

"$HUFF" frobnicate 2>/dev/null
check "unknown command exits 2" test $? -eq 2
"$HUFF" compress a b c 2>/dev/null
check "too many operands exits 2" test $? -eq 2
"$HUFF" --help | grep -q usage
check "--help prints usage" test $? -eq 0

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
