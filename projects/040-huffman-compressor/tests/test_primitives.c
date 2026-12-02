/* Unit tests for the building blocks: bit I/O, the heap and CRC-32. */
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "bitio.h"
#include "crc32.h"
#include "heap.h"
#include "test.h"

static bit_writer writer;
static bit_reader reader;

TEST(bitio_roundtrip_mixed_widths)
{
    enum { N = 5000 };
    static uint32_t values[N];
    static unsigned widths[N];
    unsigned long long seed = 42;

    FILE *fp = tmpfile();
    bw_init(&writer, fp);
    uint64_t total_bits = 0;
    for (int i = 0; i < N; i++) {
        widths[i] = (unsigned)(rng_next(&seed) % 33);      /* 0..32 bits */
        uint64_t mask = (UINT64_C(1) << widths[i]) - 1;
        values[i] = (uint32_t)(rng_next(&seed) & mask);
        bw_put(&writer, values[i], widths[i]);
        total_bits += widths[i];
    }
    CHECK_EQ(bw_finish(&writer), 0);
    CHECK_EQ(writer.bytes_out, (total_bits + 7) / 8);

    rewind(fp);
    br_init(&reader, fp);
    for (int i = 0; i < N; i++) {
        uint32_t v = 0;
        for (unsigned b = 0; b < widths[i]; b++)
            v = (v << 1) | (uint32_t)br_bit(&reader);
        if (v != values[i]) {
            CHECK_EQ(v, values[i]);
            break;
        }
    }
    CHECK_EQ(br_at_clean_end(&reader), 1);
    fclose(fp);
}

TEST(bitio_pads_last_byte_with_zeros)
{
    FILE *fp = tmpfile();
    bw_init(&writer, fp);
    bw_put(&writer, 0x5, 3);          /* 101 */
    bw_put(&writer, 0x1, 1);          /* 1   */
    CHECK_EQ(bw_finish(&writer), 0);
    size_t n;
    unsigned char *bytes = slurp(fp, &n);
    CHECK_EQ(n, 1);
    CHECK_EQ(bytes[0], 0xB0);         /* 1011 0000 */
    free(bytes);
    fclose(fp);
}

TEST(bitio_reader_reports_eof)
{
    FILE *fp = file_with("\xFF", 1);
    br_init(&reader, fp);
    for (int i = 0; i < 8; i++)
        CHECK_EQ(br_bit(&reader), 1);
    CHECK_EQ(br_bit(&reader), -1);
    CHECK(!reader.failed);
    fclose(fp);
}

TEST(bitio_clean_end_detection)
{
    /* 3 meaningful bits, zero padding, nothing after: clean. */
    FILE *fp = file_with("\xA0", 1);
    br_init(&reader, fp);
    for (int i = 0; i < 3; i++)
        br_bit(&reader);
    CHECK_EQ(br_at_clean_end(&reader), 1);
    fclose(fp);

    /* Non-zero padding bit. */
    fp = file_with("\xA1", 1);
    br_init(&reader, fp);
    for (int i = 0; i < 3; i++)
        br_bit(&reader);
    CHECK_EQ(br_at_clean_end(&reader), 0);
    fclose(fp);

    /* An extra byte after the stream. */
    fp = file_with("\xA0\x00", 2);
    br_init(&reader, fp);
    for (int i = 0; i < 3; i++)
        br_bit(&reader);
    CHECK_EQ(br_at_clean_end(&reader), 0);
    fclose(fp);
}

TEST(heap_orders_by_weight_then_id)
{
    min_heap h;
    CHECK_EQ(heap_init(&h, 8), 0);
    const heap_item in[] = { { 5, 1 }, { 2, 7 }, { 5, 0 }, { 9, 2 },
                             { 2, 3 }, { 1, 6 }, { 7, 4 }, { 5, 5 } };
    for (size_t i = 0; i < 8; i++)
        CHECK_EQ(heap_push(&h, in[i]), 0);
    const heap_item want[] = { { 1, 6 }, { 2, 3 }, { 2, 7 }, { 5, 0 },
                               { 5, 1 }, { 5, 5 }, { 7, 4 }, { 9, 2 } };
    for (size_t i = 0; i < 8; i++) {
        heap_item got;
        CHECK_EQ(heap_pop(&h, &got), 0);
        CHECK_EQ(got.weight, want[i].weight);
        CHECK_EQ(got.id, want[i].id);
    }
    heap_free(&h);
}

TEST(heap_rejects_overflow_and_underflow)
{
    min_heap h;
    heap_item item = { 1, 1 };
    CHECK_EQ(heap_init(&h, 1), 0);
    CHECK_EQ(heap_pop(&h, &item), -1);
    CHECK_EQ(heap_push(&h, item), 0);
    CHECK_EQ(heap_push(&h, item), -1);
    heap_free(&h);
}

TEST(crc32_known_vector_and_incremental)
{
    const char *check = "123456789";
    CHECK_EQ(crc32_update(0, check, 9), 0xCBF43926u);   /* standard check */
    CHECK_EQ(crc32_update(0, "", 0), 0);
    uint32_t c = crc32_update(0, check, 4);
    c = crc32_update(c, check + 4, 5);
    CHECK_EQ(c, 0xCBF43926u);
}
