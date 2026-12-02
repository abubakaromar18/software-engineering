/*
 * test.h — a deliberately tiny test harness: CHECK macros that record a
 * failure and continue, plus helpers for running the codec on memory.
 *
 * Every test is listed once in TEST_LIST below; the X-macro generates the
 * prototypes here and the run table in test_main.c, so adding a test is a
 * one-line change and the compiler catches a missing definition.
 */
#ifndef TEST_H
#define TEST_H

#include <stddef.h>
#include <stdio.h>

#include "huff.h"

#define TEST_LIST(X)                                \
    X(bitio_roundtrip_mixed_widths)                 \
    X(bitio_pads_last_byte_with_zeros)              \
    X(bitio_reader_reports_eof)                     \
    X(bitio_clean_end_detection)                    \
    X(heap_orders_by_weight_then_id)                \
    X(heap_rejects_overflow_and_underflow)          \
    X(crc32_known_vector_and_incremental)           \
    X(lengths_match_textbook_example)               \
    X(lengths_trivial_alphabets)                    \
    X(lengths_form_complete_code_for_random_input)  \
    X(lengths_respect_limit_on_fibonacci_weights)   \
    X(canonical_codes_textbook_example)             \
    X(canonical_codes_are_prefix_free)              \
    X(decoder_rejects_invalid_length_sets)          \
    X(roundtrip_empty_input)                        \
    X(roundtrip_single_byte)                        \
    X(roundtrip_one_repeated_symbol)                \
    X(roundtrip_all_byte_values)                    \
    X(roundtrip_random_sizes)                       \
    X(roundtrip_length_limited_input)               \
    X(text_compresses_and_stats_add_up)             \
    X(output_is_deterministic)                      \
    X(compress_rejects_unseekable_input)            \
    X(analyze_matches_compress)                     \
    X(corrupt_bad_magic_and_version)                \
    X(corrupt_truncated_header_and_table)           \
    X(corrupt_bad_symbol_table)                     \
    X(corrupt_truncated_payload)                    \
    X(corrupt_trailing_garbage)                     \
    X(corrupt_every_single_bit_flip_is_detected)    \
    X(corrupt_random_garbage_never_crashes)

#define DECLARE_TEST(name) void test_##name(void);
TEST_LIST(DECLARE_TEST)
#undef DECLARE_TEST

#define TEST(name) void test_##name(void)

extern int test_failures;

#define CHECK(cond)                                                       \
    do {                                                                  \
        if (!(cond)) {                                                    \
            fprintf(stderr, "    %s:%d: CHECK(%s) failed\n",              \
                    __FILE__, __LINE__, #cond);                           \
            test_failures++;                                              \
        }                                                                 \
    } while (0)

#define CHECK_EQ(a, b)                                                    \
    do {                                                                  \
        unsigned long long va_ = (unsigned long long)(a);                 \
        unsigned long long vb_ = (unsigned long long)(b);                 \
        if (va_ != vb_) {                                                 \
            fprintf(stderr, "    %s:%d: %s == %s failed (%llu vs %llu)\n",\
                    __FILE__, __LINE__, #a, #b, va_, vb_);                \
            test_failures++;                                              \
        }                                                                 \
    } while (0)

/* ---- helpers (helpers.c) ---------------------------------------------- */

/* A readable, seekable FILE* holding a copy of data (a tmpfile()). */
FILE *file_with(const void *data, size_t len);

/* Read `fp` from the start to EOF into a malloc'd buffer. */
unsigned char *slurp(FILE *fp, size_t *len);

/* Run the codec over memory; the result buffer is malloc'd (NULL on error). */
unsigned char *compress_mem(const void *data, size_t len, size_t *out_len,
                            huff_status *st, huff_stats *stats);
unsigned char *decompress_mem(const void *data, size_t len, size_t *out_len,
                              huff_status *st);

/* Deterministic PRNG (xorshift64*) so failures are reproducible. */
unsigned long long rng_next(unsigned long long *state);

#endif /* TEST_H */
