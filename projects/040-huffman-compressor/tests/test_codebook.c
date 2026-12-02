/* Unit tests for code-length construction, canonical codes and the decoder
 * tables. */
#include <stdint.h>
#include <string.h>

#include "codebook.h"
#include "test.h"

static uint64_t cost(const uint64_t freq[HUFF_SYMBOLS], const uint8_t len[HUFF_SYMBOLS])
{
    uint64_t bits = 0;
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        bits += freq[s] * len[s];
    return bits;
}

static unsigned longest(const uint8_t len[HUFF_SYMBOLS])
{
    unsigned m = 0;
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        if (len[s] > m)
            m = len[s];
    return m;
}

/* The classic CLRS example: a:45 b:13 c:12 d:16 e:9 f:5 (thousands). */
static void textbook_freq(uint64_t freq[HUFF_SYMBOLS])
{
    memset(freq, 0, HUFF_SYMBOLS * sizeof freq[0]);
    freq['a'] = 45; freq['b'] = 13; freq['c'] = 12;
    freq['d'] = 16; freq['e'] = 9;  freq['f'] = 5;
}

TEST(lengths_match_textbook_example)
{
    uint64_t freq[HUFF_SYMBOLS];
    uint8_t len[HUFF_SYMBOLS];
    textbook_freq(freq);
    CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
    CHECK_EQ(len['a'], 1);
    CHECK_EQ(len['b'], 3);
    CHECK_EQ(len['c'], 3);
    CHECK_EQ(len['d'], 3);
    CHECK_EQ(len['e'], 4);
    CHECK_EQ(len['f'], 4);
    CHECK_EQ(cost(freq, len), 224);           /* optimal cost from CLRS */
}

TEST(lengths_trivial_alphabets)
{
    uint64_t freq[HUFF_SYMBOLS] = { 0 };
    uint8_t len[HUFF_SYMBOLS];

    CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
    CHECK_EQ(longest(len), 0);                /* nothing to code */

    freq['z'] = 1000;
    CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
    CHECK_EQ(len['z'], 1);                    /* one symbol still needs a bit */
    CHECK_EQ(longest(len), 1);

    freq['y'] = 1;
    CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
    CHECK_EQ(len['y'], 1);
    CHECK_EQ(len['z'], 1);

    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        freq[s] = 7;                          /* uniform -> flat 8-bit code */
    CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        CHECK_EQ(len[s], 8);
}

TEST(lengths_form_complete_code_for_random_input)
{
    unsigned long long seed = 7;
    for (int round = 0; round < 200; round++) {
        uint64_t freq[HUFF_SYMBOLS] = { 0 };
        uint8_t len[HUFF_SYMBOLS];
        unsigned used = 0;
        for (unsigned s = 0; s < HUFF_SYMBOLS; s++) {
            if (rng_next(&seed) % 3 == 0) {
                freq[s] = 1 + rng_next(&seed) % 100000;
                used++;
            }
        }
        CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
        /* Huffman codes are full binary trees: the Kraft sum is exactly 1. */
        if (used >= 2)
            CHECK_EQ(cb_kraft_slack(len, HUFF_MAX_CODE_LEN), 0);
        for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
            CHECK_EQ(len[s] == 0, freq[s] == 0);
    }
}

TEST(lengths_respect_limit_on_fibonacci_weights)
{
    /* Fibonacci weights produce the deepest possible tree: n symbols ->
     * depth n-1. 30 symbols would need 29-bit codes without limiting. */
    uint64_t freq[HUFF_SYMBOLS] = { 0 };
    uint8_t len[HUFF_SYMBOLS];
    uint64_t a = 1, b = 1;
    for (unsigned s = 0; s < 30; s++) {
        freq[s] = a;
        uint64_t c = a + b;
        a = b;
        b = c;
    }
    CHECK_EQ(cb_build_lengths(freq, 32, len), 0);
    CHECK_EQ(longest(len), 29);               /* unrestricted depth */
    uint64_t optimal = cost(freq, len);

    CHECK_EQ(cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len), 0);
    CHECK(longest(len) <= HUFF_MAX_CODE_LEN);
    CHECK_EQ(cb_kraft_slack(len, HUFF_MAX_CODE_LEN), 0);
    CHECK_EQ(longest(len), HUFF_MAX_CODE_LEN);
    /* Limiting costs a little, but only on the rarest symbols. */
    CHECK(cost(freq, len) >= optimal);
    CHECK(cost(freq, len) <= optimal + optimal / 10000);

    CHECK_EQ(cb_build_lengths(freq, 8, len), 0);   /* the tightest limit */
    CHECK(longest(len) <= 8);
    CHECK_EQ(cb_kraft_slack(len, 8), 0);
}

TEST(canonical_codes_textbook_example)
{
    uint64_t freq[HUFF_SYMBOLS];
    uint8_t len[HUFF_SYMBOLS];
    uint32_t code[HUFF_SYMBOLS];
    textbook_freq(freq);
    cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len);
    CHECK_EQ(cb_assign_codes(len, HUFF_MAX_CODE_LEN, code), 0);
    CHECK_EQ(code['a'], 0x0);     /* 0    */
    CHECK_EQ(code['b'], 0x4);     /* 100  */
    CHECK_EQ(code['c'], 0x5);     /* 101  */
    CHECK_EQ(code['d'], 0x6);     /* 110  */
    CHECK_EQ(code['e'], 0xE);     /* 1110 */
    CHECK_EQ(code['f'], 0xF);     /* 1111 */
}

TEST(canonical_codes_are_prefix_free)
{
    unsigned long long seed = 99;
    uint64_t freq[HUFF_SYMBOLS];
    uint8_t len[HUFF_SYMBOLS];
    uint32_t code[HUFF_SYMBOLS];
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        freq[s] = rng_next(&seed) % 4 ? 1 + rng_next(&seed) % 5000 : 0;
    cb_build_lengths(freq, HUFF_MAX_CODE_LEN, len);
    CHECK_EQ(cb_assign_codes(len, HUFF_MAX_CODE_LEN, code), 0);

    int violations = 0;
    for (unsigned x = 0; x < HUFF_SYMBOLS; x++) {
        for (unsigned y = 0; y < HUFF_SYMBOLS; y++) {
            if (x == y || !len[x] || !len[y] || len[x] > len[y])
                continue;
            /* Is code[x] a prefix of code[y]? */
            if ((code[y] >> (len[y] - len[x])) == code[x])
                violations++;
        }
    }
    CHECK_EQ(violations, 0);
}

TEST(decoder_rejects_invalid_length_sets)
{
    cb_decoder d;
    uint8_t len[HUFF_SYMBOLS] = { 0 };
    uint32_t code[HUFF_SYMBOLS];

    len['a'] = len['b'] = len['c'] = 1;       /* three 1-bit codes */
    CHECK(cb_kraft_slack(len, HUFF_MAX_CODE_LEN) < 0);
    CHECK_EQ(cb_decoder_init(&d, len), -1);
    CHECK_EQ(cb_assign_codes(len, HUFF_MAX_CODE_LEN, code), -1);

    memset(len, 0, sizeof len);
    len['a'] = len['b'] = 2;                  /* incomplete, two symbols */
    CHECK_EQ(cb_decoder_init(&d, len), -1);

    memset(len, 0, sizeof len);
    len['a'] = HUFF_MAX_CODE_LEN + 1;         /* too long */
    CHECK_EQ(cb_decoder_init(&d, len), -1);

    memset(len, 0, sizeof len);
    len['a'] = 1;                             /* lone symbol is allowed */
    CHECK_EQ(cb_decoder_init(&d, len), 0);
    CHECK_EQ(d.nsym, 1);
}
