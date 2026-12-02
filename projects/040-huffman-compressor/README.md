# Huffman Compressor

`huff` is a file compressor and decompressor written in C11. It uses a static
**canonical Huffman** code and has no dependencies beyond libc and POSIX. It
is split into a small library (`libhuff`) and a command-line tool. The tests
cover every layer: the bit I/O, the priority queue, code construction, the
container format and hostile input to the decoder.

```text
$ huff compress -v src/codebook.c codebook.huf
huff: compressed 6893 -> 4345 bytes (63.0% of original)
      87 distinct symbols, longest code 13 bits, 4.818 bits/symbol, header 194 bytes

$ printf 'abracadabra' | huff codes
byte   char         count bits  code
0x61   'a'              5    1  0
0x62   'b'              2    3  100
0x63   'c'              1    3  101
0x64   'd'              1    3  110
0x72   'r'              2    3  111
```

## What it does

- **Compress / decompress** files or pipes (`huff c`, `huff d`). Input and
  output default to stdin and stdout.
- **Canonical codes.** Only each symbol's code *length* is stored. The
  encoder and decoder both derive the same codes from the lengths, so the
  header costs 2 bytes per symbol that is used.
- **Length-limited codes.** No code is longer than 24 bits, however skewed
  the input. The limiter is the JPEG Annex K.3 algorithm, explained below.
- **Integrity checks.** The header stores the original length and a CRC-32.
  The decoder rejects truncated data, trailing bytes, non-zero padding bits,
  invalid code tables and checksum mismatches, each with its own error code.
- **Safe CLI behaviour.** It won't overwrite an existing file without `-f`,
  and it won't write binary data to a terminal. If decompression fails, it
  deletes the partial output file. `-v` prints statistics.
- **`huff codes`** prints the frequency and code table for any input. It is
  useful for learning and for debugging.

## Container format

```text
offset  size   field
0       4      magic "HUFZ"
4       1      format version (1)
5       1      flags (must be 0)
6       8      original length (u64, little-endian)
14      4      CRC-32 of the original data (u32, little-endian)
18      2      N = number of coded symbols (u16, 0..256)
20      2N     (symbol, code length) pairs
20+2N   ...    Huffman bitstream, MSB-first, zero-padded to a byte boundary
```

Here is `abracadabra` compressed: 11 bytes of input, 3 bytes of payload. On a
tiny input like this the 30-byte header dominates.

```text
48 55 46 5a 01 00 | 0b 00 00 00 00 00 00 00 | b7 f9 ea 17 | 05 00
61 01 62 03 63 03 64 03 72 03 | 4e ac 9c
```

## Architecture

```mermaid
flowchart LR
    CLI["main.c<br/>CLI, argument parsing,<br/>stdin spooling, cleanup"] --> API["huff.c<br/>container format,<br/>compress / decompress pipelines"]
    API --> CB["codebook.c<br/>lengths → canonical codes<br/>→ decoder tables"]
    API --> BIO["bitio.c<br/>buffered MSB-first<br/>bit writer / reader"]
    API --> CRC["crc32.c"]
    CB --> HEAP["heap.c<br/>min-heap with<br/>deterministic tie-break"]
    CB --> BIO
```

The data path:

```text
compress:   input ──pass 1──▶ histogram + CRC ──▶ Huffman tree depths ──▶ limit to 24 bits
                                                                 │
            input ──pass 2──▶ canonical code per byte ──▶ bit writer ──▶ header + payload

decompress: header ──▶ validate ──▶ count/symbol tables ──▶ decode N symbols bit by bit
                                                               ──▶ clean-end check ──▶ CRC check
```

| File | Responsibility |
|------|----------------|
| `include/huff.h` | The public API: status codes, stats, `huff_compress`, `huff_decompress`, `huff_analyze` |
| `src/huff.c` | Header serialisation and validation, the two-pass encoder and the decoder loop |
| `src/codebook.c` | Huffman tree, length limiting, canonical code assignment, puff-style decoding |
| `src/heap.c` | Fixed-capacity binary min-heap ordered by (weight, id) |
| `src/bitio.c` | Bit packing with 8 KiB buffers and sticky errors |
| `src/crc32.c` | Table-driven CRC-32 (IEEE, as used by zlib and PNG) |
| `src/main.c` | The CLI. It contains no compression logic. |

## Engineering concepts and design decisions

**Layered design with a narrow public API.** The CLI only includes
`huff.h`. Bit I/O, the heap and the codebook are internal modules with their
own headers, so each one is unit-tested on its own. The library takes
`FILE*` streams, so callers can use it on files, pipes or `tmpfile()`s
without going through the CLI.

**Canonical Huffman codes.** Storing the tree itself takes awkward
variable-length serialisation. Storing the lengths and assigning codes in
canonical order (shorter codes first, ties broken by byte value, as in
RFC 1951 §3.2.2) keeps the header small and simple. It also allows a fast
decoder: codes of one length are consecutive integers, so `cb_decode` needs
just a count and a first-code value per length (the method zlib's `puff.c`
uses). There is no pointer-chasing through a tree. *Trade-off:* the decoder
reads one bit at a time, about 60 MB/s here. A table-driven decoder that
looks up 8–10 bits at a time would be several times faster, at the cost of
more code (see Extensions).

**Length limiting by moving leaves.** Skewed input (Fibonacci-distributed
frequencies, for example) can make an optimal Huffman tree arbitrarily deep.
The encoder first builds the optimal tree and keeps only the number of
leaves at each depth. The deepest leaves are then promoted using the JPEG
Annex K.3 move: two siblings at depth *i* become one leaf at *i−1*, and a
shallower leaf at *j* splits into two leaves at *j+1*. Both moves keep the
Kraft sum at exactly 1, so the code stays complete. The cost falls only on
the rarest symbols. In the test with 30 Fibonacci weights, limiting a 29-bit
tree to 24 bits costs less than 0.01% in size. *Trade-off:* package-merge
gives the exact optimum, but it is more complex. A first version halved all
weights until the tree fit, which was simpler but flattened the code far
more than needed (down to 14 bits). The tests now pin the better behaviour.

**Determinism.** Ties in the heap are broken by node id, and ties when
assigning lengths are broken by byte value. The same input therefore always
gives byte-identical output, which the tests check.

**Two-pass static coding.** A static code needs the full histogram before
encoding, so `huff_compress` reads the input twice and requires a seekable
stream. The CLI handles pipes by copying stdin to an anonymous `tmpfile()`
first. The library itself returns `HUFF_E_SEEK` instead of buffering data
silently. Pass 2 counts the bytes again, so a file that changes between the
passes is reported, not archived incorrectly. *Trade-off:* adaptive Huffman
needs only one pass but is slower and more complex. Static coding with a
header is what DEFLATE's dynamic blocks use.

**Defensive decoding.** Treat every input as hostile. The header is fully
validated before it is used: magic, version, flags, symbol count, duplicate
or zero-length entries, lengths over 24 bits, and Kraft over- or
under-subscription. The decoder reads exactly as many symbols as the header
declares. It then requires the padding bits to be zero and the stream to
end there, and finally checks the CRC. One test flips **every bit** of a
valid archive, one at a time, and checks that every flip is detected. A
small fuzz loop runs under ASan and UBSan with `make sanitize`.

**Error handling.** Each failure has its own `huff_status`, and
`huff_strerror` turns it into a message. The bit writer's errors are
*sticky*, so the hot loop needs no checks and the error surfaces once, in
`bw_finish`. The CLI maps statuses to exit codes: 0 for success, 1 for a
runtime error, 2 for a usage error. It never leaves a partly written output
file behind.

**Strict build.** The code compiles with `-std=c11 -Wall -Wextra -Wpedantic
-Wshadow -Wconversion -Werror`. `make sanitize` runs the whole suite under
AddressSanitizer and UndefinedBehaviorSanitizer. `make valgrind` treats any
leak as an error.

## Build, run, test

You need a C11 compiler, `make`, and a POSIX system (Linux or macOS).

```sh
make                 # build/huff and build/unit_tests
make test            # 31 unit tests + 17 CLI end-to-end checks
make sanitize        # everything again under ASan + UBSan
make valgrind        # unit tests under valgrind, leaks are errors
./build/unit_tests corrupt   # run only tests whose name contains "corrupt"
```

```sh
./build/huff compress  notes.txt notes.huf      # file to file
./build/huff decompress notes.huf notes.txt.out
tar cf - src | ./build/huff c > src.tar.huf     # works in pipelines
./build/huff d < src.tar.huf | tar tf -
./build/huff codes notes.txt                    # inspect the code table
```

Options go before the file operands: `huff c -v -f in out`.

### Test suite

| Area | What is covered |
|------|-----------------|
| Bit I/O | Round trip of 5,000 random values 0–32 bits wide, zero padding, EOF, detection of a clean end, dirty padding and trailing bytes |
| Heap | Ordering by weight and then id, overflow and underflow |
| CRC-32 | The standard check value `0xCBF43926`, and incremental updates matching a one-shot computation |
| Code lengths | The CLRS textbook example (optimal cost 224), empty, single-symbol and uniform alphabets, Kraft completeness on 200 random histograms, the Fibonacci worst case at 32, 24 and 8 bits |
| Canonical codes | Exact codes for the textbook example, pairwise prefix-freeness, rejection of oversubscribed, incomplete and over-long length sets |
| Round trips | Empty input, one byte, 100 KB of one symbol (exactly 1 bit per byte), all 256 byte values, sizes on either side of every buffer boundary, a length-limited Fibonacci corpus |
| Stats and API | Header and payload arithmetic, ratio on English text, deterministic output, `HUFF_E_SEEK` on a pipe, `huff_analyze` agreeing with `huff_compress` |
| Hostile input | Bad magic, version or flags; truncated header, table or payload; bad symbol tables; trailing garbage; every single-bit flip; 600 random buffers |
| CLI (`cli_test.sh`) | File and pipe round trips, `-`, `-v`, overwrite protection and `-f`, `codes`, corrupt input (exit 1, partial output removed), usage errors (exit 2) |

## Possible extensions

- **Table-driven decoding.** Look up the next 9–10 bits in one table to
  decode most symbols in a single step, and fall back to the
  bit-at-a-time loop for long codes.
- **Block mode.** Split large inputs into blocks of about 64 KiB, each with
  its own code table. This adapts to data whose statistics change, and it
  allows streaming compression without two passes.
- **Package-merge** for length limiting with a guaranteed optimum, and a
  benchmark against the current heuristic.
- **Order-1 context modelling.** Use one code table per previous byte.
- **Combine with LZ77** to get a small DEFLATE-like compressor.
- A **raw-storage fallback** when coding would make the data bigger (for
  example, random bytes or very small inputs like the `abracadabra` example).
