#include <stdlib.h>
#include <string.h>

#include "test.h"

FILE *file_with(const void *data, size_t len)
{
    FILE *fp = tmpfile();
    if (!fp)
        return NULL;
    if ((len && fwrite(data, 1, len, fp) != len) || fseek(fp, 0, SEEK_SET) != 0) {
        fclose(fp);
        return NULL;
    }
    return fp;
}

unsigned char *slurp(FILE *fp, size_t *len)
{
    size_t cap = 4096, n = 0, got;
    unsigned char *buf = malloc(cap);
    if (!buf || fseek(fp, 0, SEEK_SET) != 0) {
        free(buf);
        return NULL;
    }
    while ((got = fread(buf + n, 1, cap - n, fp)) > 0) {
        n += got;
        if (n == cap) {
            unsigned char *bigger = realloc(buf, cap *= 2);
            if (!bigger) {
                free(buf);
                return NULL;
            }
            buf = bigger;
        }
    }
    *len = n;
    return buf;
}

static unsigned char *run(int compress, const void *data, size_t len,
                          size_t *out_len, huff_status *st, huff_stats *stats)
{
    FILE *in = file_with(data, len);
    FILE *out = tmpfile();
    unsigned char *result = NULL;
    huff_stats ignored;
    *st = HUFF_E_IO;
    if (in && out) {
        *st = compress ? huff_compress(in, out, stats ? stats : &ignored)
                       : huff_decompress(in, out, stats ? stats : &ignored);
        if (*st == HUFF_OK)
            result = slurp(out, out_len);
    }
    if (in)
        fclose(in);
    if (out)
        fclose(out);
    return result;
}

unsigned char *compress_mem(const void *data, size_t len, size_t *out_len,
                            huff_status *st, huff_stats *stats)
{
    return run(1, data, len, out_len, st, stats);
}

unsigned char *decompress_mem(const void *data, size_t len, size_t *out_len,
                              huff_status *st)
{
    return run(0, data, len, out_len, st, NULL);
}

unsigned long long rng_next(unsigned long long *state)
{
    unsigned long long x = *state;
    x ^= x >> 12;
    x ^= x << 25;
    x ^= x >> 27;
    *state = x;
    return x * 0x2545F4914F6CDD1DULL;
}
