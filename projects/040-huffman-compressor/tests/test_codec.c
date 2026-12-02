/* End-to-end tests of huff_compress / huff_decompress through the public
 * API, including hostile input to the decoder. */
#define _POSIX_C_SOURCE 200809L /* fdopen, pipe */

#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "test.h"

enum { FIXED_HEADER = 20 };

static const char SAMPLE_TEXT[] =
    "It was the best of times, it was the worst of times, it was the age of "
    "wisdom, it was the age of foolishness, it was the epoch of belief, it "
    "was the epoch of incredulity, it was the season of Light, it was the "
    "season of Darkness, it was the spring of hope, it was the winter of "
    "despair, we had everything before us, we had nothing before us.";

/* Compress, decompress and compare. Returns 1 if the round trip is exact. */
static int roundtrip(const void *data, size_t len, huff_stats *stats)
{
    huff_status st;
    size_t clen = 0, dlen = 0;
    unsigned char *c = compress_mem(data, len, &clen, &st, stats);
    CHECK_EQ(st, HUFF_OK);
    if (!c)
        return 0;
    unsigned char *d = decompress_mem(c, clen, &dlen, &st);
    CHECK_EQ(st, HUFF_OK);
    int same = d && dlen == len && (len == 0 || memcmp(d, data, len) == 0);
    free(c);
    free(d);
    return same;
}

/* Compress the sample text; caller frees. */
static unsigned char *sample_archive(size_t *len)
{
    huff_status st;
    return compress_mem(SAMPLE_TEXT, sizeof SAMPLE_TEXT - 1, len, &st, NULL);
}

static huff_status decode_status(const unsigned char *data, size_t len)
{
    huff_status st;
    size_t n;
    free(decompress_mem(data, len, &n, &st));
    return st;
}

TEST(roundtrip_empty_input)
{
    huff_stats s;
    CHECK(roundtrip("", 0, &s));
    CHECK_EQ(s.compressed_bytes, FIXED_HEADER);   /* header only */
    CHECK_EQ(s.distinct_symbols, 0);
}

TEST(roundtrip_single_byte)
{
    huff_stats s;
    CHECK(roundtrip("x", 1, &s));
    CHECK_EQ(s.payload_bits, 1);
    CHECK_EQ(s.compressed_bytes, FIXED_HEADER + 2 + 1);
}

TEST(roundtrip_one_repeated_symbol)
{
    enum { N = 100000 };
    unsigned char *data = malloc(N);
    memset(data, 'q', N);
    huff_stats s;
    CHECK(roundtrip(data, N, &s));
    CHECK_EQ(s.max_code_len, 1);
    CHECK_EQ(s.compressed_bytes, FIXED_HEADER + 2 + N / 8);   /* 1 bit each */
    free(data);
}

TEST(roundtrip_all_byte_values)
{
    unsigned char data[256 * 3];
    for (size_t i = 0; i < sizeof data; i++)
        data[i] = (unsigned char)(i * 7);
    huff_stats s;
    CHECK(roundtrip(data, sizeof data, &s));
    CHECK_EQ(s.distinct_symbols, 256);
    CHECK_EQ(s.max_code_len, 8);
}

TEST(roundtrip_random_sizes)
{
    /* Sizes straddle the 8 KiB bit-I/O and 16 KiB stdio chunk boundaries;
     * the alphabet size varies so code lengths vary too. */
    static const size_t sizes[] = { 2, 3, 17, 255, 4095, 8191, 8192, 8193,
                                    16383, 16384, 16385, 70001 };
    unsigned long long seed = 2024;
    for (size_t i = 0; i < sizeof sizes / sizeof sizes[0]; i++) {
        size_t n = sizes[i];
        unsigned alphabet = 2 + (unsigned)(rng_next(&seed) % 255);
        unsigned char *data = malloc(n);
        for (size_t j = 0; j < n; j++) {
            /* Skewed: squaring a uniform value favours small symbols. */
            unsigned long long r = rng_next(&seed) % alphabet;
            data[j] = (unsigned char)(r * r / alphabet);
        }
        if (!roundtrip(data, n, NULL)) {
            fprintf(stderr, "    round trip failed for size %zu\n", n);
            test_failures++;
        }
        free(data);
    }
}

TEST(roundtrip_length_limited_input)
{
    /* Symbol k appears fib(k) times: the optimal tree for 27 symbols is 26
     * deep, beyond HUFF_MAX_CODE_LEN, so the limiter must kick in. */
    enum { SYMS = 27 };
    uint64_t fib[SYMS], total = 0;
    fib[0] = fib[1] = 1;
    for (int k = 2; k < SYMS; k++)
        fib[k] = fib[k - 1] + fib[k - 2];
    for (int k = 0; k < SYMS; k++)
        total += fib[k];

    unsigned char *data = malloc(total);
    size_t pos = 0;
    for (int k = 0; k < SYMS; k++)
        for (uint64_t r = 0; r < fib[k]; r++)
            data[pos++] = (unsigned char)('A' + k);

    huff_stats s;
    CHECK(roundtrip(data, total, &s));
    CHECK_EQ(s.distinct_symbols, SYMS);
    CHECK(s.max_code_len <= HUFF_MAX_CODE_LEN);
    CHECK_EQ(s.max_code_len, HUFF_MAX_CODE_LEN);  /* limited, not flattened */
    free(data);
}

TEST(text_compresses_and_stats_add_up)
{
    /* Repeat the paragraph so the fixed header cost is amortised. */
    size_t one = sizeof SAMPLE_TEXT - 1, n = one * 50;
    char *data = malloc(n);
    for (size_t i = 0; i < 50; i++)
        memcpy(data + i * one, SAMPLE_TEXT, one);

    huff_status st;
    huff_stats s;
    size_t clen;
    unsigned char *c = compress_mem(data, n, &clen, &st, &s);
    CHECK_EQ(st, HUFF_OK);
    CHECK_EQ(s.original_bytes, n);
    CHECK_EQ(s.compressed_bytes, clen);
    CHECK_EQ(s.header_bytes, FIXED_HEADER + 2u * s.distinct_symbols);
    CHECK_EQ(clen, s.header_bytes + (s.payload_bits + 7) / 8);
    CHECK(s.payload_bits < n * 5);            /* English text: < 5 bits/char */
    CHECK(clen * 10 < n * 6);                 /* better than 60% */
    free(c);
    free(data);
}

TEST(output_is_deterministic)
{
    size_t a_len, b_len;
    unsigned char *a = sample_archive(&a_len);
    unsigned char *b = sample_archive(&b_len);
    CHECK(a && b);
    CHECK_EQ(a_len, b_len);
    CHECK(a && b && memcmp(a, b, a_len) == 0);
    CHECK(a && memcmp(a, "HUFZ\x01\x00", 6) == 0);
    free(a);
    free(b);
}

TEST(compress_rejects_unseekable_input)
{
    int fds[2];
    CHECK_EQ(pipe(fds), 0);
    CHECK_EQ(write(fds[1], "abc", 3), 3);
    close(fds[1]);
    FILE *in = fdopen(fds[0], "rb");
    FILE *out = tmpfile();
    CHECK_EQ(huff_compress(in, out, NULL), HUFF_E_SEEK);
    fclose(in);
    fclose(out);
}

TEST(analyze_matches_compress)
{
    FILE *in = file_with(SAMPLE_TEXT, sizeof SAMPLE_TEXT - 1);
    huff_table t;
    CHECK_EQ(huff_analyze(in, &t), HUFF_OK);
    fclose(in);
    CHECK_EQ(t.total, sizeof SAMPLE_TEXT - 1);

    uint64_t bits = 0;
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        bits += t.freq[s] * t.len[s];
    huff_stats s;
    CHECK(roundtrip(SAMPLE_TEXT, sizeof SAMPLE_TEXT - 1, &s));
    CHECK_EQ(bits, s.payload_bits);
}

/* ---- hostile input ----------------------------------------------------- */

TEST(corrupt_bad_magic_and_version)
{
    size_t n;
    unsigned char *a = sample_archive(&n);
    a[0] = 'X';
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    a[0] = 'H';
    a[4] = 2;                                  /* future version */
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    a[4] = 1;
    a[5] = 0x80;                               /* unknown flag */
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    a[5] = 0;
    CHECK_EQ(decode_status(a, n), HUFF_OK);
    free(a);
}

TEST(corrupt_truncated_header_and_table)
{
    size_t n;
    unsigned char *a = sample_archive(&n);
    CHECK_EQ(decode_status(a, 0), HUFF_E_FORMAT);
    CHECK_EQ(decode_status(a, 10), HUFF_E_FORMAT);
    CHECK_EQ(decode_status(a, FIXED_HEADER + 3), HUFF_E_FORMAT);
    free(a);
}

TEST(corrupt_bad_symbol_table)
{
    size_t n;
    unsigned char *a = sample_archive(&n);
    unsigned char saved[4];
    memcpy(saved, a + FIXED_HEADER, 4);

    a[FIXED_HEADER + 2] = a[FIXED_HEADER];      /* duplicate symbol */
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    memcpy(a + FIXED_HEADER, saved, 4);

    a[FIXED_HEADER + 1] = 0;                    /* zero-length code */
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    a[FIXED_HEADER + 1] = HUFF_MAX_CODE_LEN + 1;  /* too long */
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    a[FIXED_HEADER + 1] = 1;                    /* oversubscribes Kraft */
    a[FIXED_HEADER + 3] = 1;
    CHECK_EQ(decode_status(a, n), HUFF_E_CORRUPT);
    memcpy(a + FIXED_HEADER, saved, 4);

    a[18] = 0x01; a[19] = 0x01;                 /* 257 symbols */
    CHECK_EQ(decode_status(a, n), HUFF_E_FORMAT);
    free(a);
}

TEST(corrupt_truncated_payload)
{
    size_t n;
    unsigned char *a = sample_archive(&n);
    CHECK_EQ(decode_status(a, n - 1), HUFF_E_CORRUPT);
    CHECK_EQ(decode_status(a, n / 2 + 40), HUFF_E_CORRUPT);
    free(a);
}

TEST(corrupt_trailing_garbage)
{
    size_t n;
    unsigned char *a = sample_archive(&n);
    unsigned char *longer = malloc(n + 1);
    memcpy(longer, a, n);
    longer[n] = 0;
    CHECK_EQ(decode_status(longer, n + 1), HUFF_E_CORRUPT);
    free(longer);
    free(a);
}

TEST(corrupt_every_single_bit_flip_is_detected)
{
    /* Exhaustive: flip each bit of a complete archive in turn. Header damage
     * is caught by validation, payload damage by decoding, the padding
     * check or the CRC. No flip may decode as success. */
    size_t n;
    unsigned char *a = sample_archive(&n);
    int undetected = 0;
    for (size_t byte = 0; byte < n; byte++) {
        for (int bit = 0; bit < 8; bit++) {
            a[byte] ^= (unsigned char)(1u << bit);
            if (decode_status(a, n) == HUFF_OK) {
                fprintf(stderr, "    undetected flip at byte %zu bit %d\n", byte, bit);
                undetected++;
            }
            a[byte] ^= (unsigned char)(1u << bit);
        }
    }
    CHECK_EQ(undetected, 0);
    CHECK_EQ(decode_status(a, n), HUFF_OK);
    free(a);
}

TEST(corrupt_random_garbage_never_crashes)
{
    /* A cheap fuzz loop: a valid header followed by random payload, and
     * fully random buffers. Run under `make sanitize` to catch UB. */
    size_t n;
    unsigned char *a = sample_archive(&n);
    unsigned long long seed = 1;
    size_t header = FIXED_HEADER + 2u * (a[18] | (unsigned)a[19] << 8);
    unsigned char buf[600];
    for (int round = 0; round < 300; round++) {
        size_t len = header + rng_next(&seed) % (sizeof buf - header);
        memcpy(buf, a, header);
        for (size_t i = header; i < len; i++)
            buf[i] = (unsigned char)rng_next(&seed);
        CHECK(decode_status(buf, len) != HUFF_OK);

        for (size_t i = 0; i < len; i++)
            buf[i] = (unsigned char)rng_next(&seed);
        CHECK(decode_status(buf, len) != HUFF_OK);
    }
    free(a);
}
