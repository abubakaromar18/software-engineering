/*
 * huff.c — container format and the compress/decompress pipelines.
 *
 * Compression is two-pass: pass 1 counts byte frequencies and computes the
 * CRC, pass 2 re-reads the input and emits codes. Decompression is a single
 * pass driven by the original length stored in the header.
 */
#define _POSIX_C_SOURCE 200809L /* fseeko / ftello */

#include "huff.h"

#include <stdlib.h>
#include <string.h>
#include <sys/types.h>

#include "bitio.h"
#include "codebook.h"
#include "crc32.h"

static const unsigned char MAGIC[4] = { 'H', 'U', 'F', 'Z' };
enum {
    FORMAT_VERSION = 1,
    FIXED_HEADER = 20,       /* bytes before the symbol table */
    IO_CHUNK = 16384
};

/* ---- little-endian helpers ------------------------------------------- */

static void put_le(unsigned char *p, uint64_t v, unsigned n)
{
    for (unsigned i = 0; i < n; i++)
        p[i] = (unsigned char)(v >> (8 * i));
}

static uint64_t get_le(const unsigned char *p, unsigned n)
{
    uint64_t v = 0;
    for (unsigned i = 0; i < n; i++)
        v |= (uint64_t)p[i] << (8 * i);
    return v;
}

/* ---- shared pieces ---------------------------------------------------- */

const char *huff_strerror(huff_status status)
{
    switch (status) {
    case HUFF_OK:         return "success";
    case HUFF_E_IO:       return "I/O error";
    case HUFF_E_NOMEM:    return "out of memory";
    case HUFF_E_SEEK:     return "input is not seekable";
    case HUFF_E_FORMAT:   return "not a valid huff file (bad header)";
    case HUFF_E_CORRUPT:  return "compressed data is corrupt or truncated";
    case HUFF_E_CHECKSUM: return "checksum mismatch: data is corrupt";
    }
    return "unknown error";
}

/* Pass 1: count every byte until EOF and fold it into the CRC. */
static huff_status scan(FILE *in, huff_table *t, uint32_t *crc)
{
    unsigned char buf[IO_CHUNK];
    size_t n;
    memset(t, 0, sizeof *t);
    *crc = 0;
    while ((n = fread(buf, 1, sizeof buf, in)) > 0) {
        for (size_t i = 0; i < n; i++)
            t->freq[buf[i]]++;
        t->total += n;
        *crc = crc32_update(*crc, buf, n);
    }
    return ferror(in) ? HUFF_E_IO : HUFF_OK;
}

static huff_status build_codes(huff_table *t)
{
    if (cb_build_lengths(t->freq, HUFF_MAX_CODE_LEN, t->len) != 0)
        return HUFF_E_NOMEM;
    /* Cannot fail: the lengths come from a real tree within the limit. */
    cb_assign_codes(t->len, HUFF_MAX_CODE_LEN, t->code);
    return HUFF_OK;
}

huff_status huff_analyze(FILE *in, huff_table *table)
{
    uint32_t crc;
    huff_status st = scan(in, table, &crc);
    return st != HUFF_OK ? st : build_codes(table);
}

/* ---- compression ------------------------------------------------------ */

/* Serialise the header into buf (large enough for 256 pairs); returns its
 * length in bytes. */
static size_t encode_header(const huff_table *t, uint32_t crc,
                            unsigned char *buf, unsigned *nsym_out)
{
    unsigned nsym = 0;
    memcpy(buf, MAGIC, 4);
    buf[4] = FORMAT_VERSION;
    buf[5] = 0;
    put_le(buf + 6, t->total, 8);
    put_le(buf + 14, crc, 4);
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++) {
        if (t->len[s] == 0)
            continue;
        buf[FIXED_HEADER + 2 * nsym] = (unsigned char)s;
        buf[FIXED_HEADER + 2 * nsym + 1] = t->len[s];
        nsym++;
    }
    put_le(buf + 18, nsym, 2);
    *nsym_out = nsym;
    return FIXED_HEADER + 2u * nsym;
}

huff_status huff_compress(FILE *in, FILE *out, huff_stats *stats)
{
    off_t start = ftello(in);
    if (start < 0)
        return HUFF_E_SEEK;

    huff_table t;
    uint32_t crc;
    huff_status st = scan(in, &t, &crc);
    if (st == HUFF_OK)
        st = build_codes(&t);
    if (st != HUFF_OK)
        return st;
    if (fseeko(in, start, SEEK_SET) != 0)
        return HUFF_E_SEEK;

    unsigned char header[FIXED_HEADER + 2 * HUFF_SYMBOLS];
    unsigned nsym;
    size_t header_len = encode_header(&t, crc, header, &nsym);
    if (fwrite(header, 1, header_len, out) != header_len)
        return HUFF_E_IO;

    /* Pass 2: encode. Re-count so a file that changed between the passes
     * is reported instead of silently producing a bad archive. The bit
     * writer carries an 8 KiB buffer, so it lives on the heap. */
    bit_writer *bw = malloc(sizeof *bw);
    if (!bw)
        return HUFF_E_NOMEM;
    bw_init(bw, out);
    unsigned char buf[IO_CHUNK];
    uint64_t seen = 0, bits = 0;
    int vanished = 0;   /* a byte that did not exist during pass 1 */
    size_t n;
    while (!vanished && (n = fread(buf, 1, sizeof buf, in)) > 0) {
        for (size_t i = 0; i < n && !vanished; i++) {
            unsigned char b = buf[i];
            vanished = t.len[b] == 0;
            bw_put(bw, t.code[b], t.len[b]);
            bits += t.len[b];
        }
        seen += n;
    }
    int write_failed = bw_finish(bw) != 0 || fflush(out) != 0;
    uint64_t payload_bytes = bw->bytes_out;
    free(bw);
    if (vanished || ferror(in) || seen != t.total || write_failed)
        return HUFF_E_IO;

    if (stats) {
        unsigned maxlen = 0;
        for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
            if (t.len[s] > maxlen)
                maxlen = t.len[s];
        stats->original_bytes = t.total;
        stats->header_bytes = header_len;
        stats->compressed_bytes = header_len + payload_bytes;
        stats->payload_bits = bits;
        stats->distinct_symbols = nsym;
        stats->max_code_len = maxlen;
    }
    return HUFF_OK;
}

/* ---- decompression ---------------------------------------------------- */

typedef struct {
    uint64_t length;
    uint32_t crc;
    unsigned nsym;
    unsigned max_len;
    uint8_t len[HUFF_SYMBOLS];
} header_info;

static huff_status read_header(FILE *in, header_info *h)
{
    unsigned char fixed[FIXED_HEADER];
    if (fread(fixed, 1, FIXED_HEADER, in) != FIXED_HEADER)
        return ferror(in) ? HUFF_E_IO : HUFF_E_FORMAT;
    if (memcmp(fixed, MAGIC, 4) != 0 || fixed[4] != FORMAT_VERSION || fixed[5] != 0)
        return HUFF_E_FORMAT;

    memset(h, 0, sizeof *h);
    h->length = get_le(fixed + 6, 8);
    h->crc = (uint32_t)get_le(fixed + 14, 4);
    h->nsym = (unsigned)get_le(fixed + 18, 2);
    if (h->nsym > HUFF_SYMBOLS)
        return HUFF_E_FORMAT;

    unsigned char pairs[2 * HUFF_SYMBOLS];
    if (fread(pairs, 1, 2u * h->nsym, in) != 2u * h->nsym)
        return ferror(in) ? HUFF_E_IO : HUFF_E_FORMAT;
    for (unsigned i = 0; i < h->nsym; i++) {
        unsigned sym = pairs[2 * i], len = pairs[2 * i + 1];
        if (len == 0 || len > HUFF_MAX_CODE_LEN || h->len[sym] != 0)
            return HUFF_E_FORMAT;          /* bad or duplicate entry */
        h->len[sym] = (uint8_t)len;
        if (len > h->max_len)
            h->max_len = len;
    }
    /* Empty input has no symbols; anything else needs at least one. */
    if ((h->length == 0) != (h->nsym == 0))
        return HUFF_E_CORRUPT;
    return HUFF_OK;
}

/* Decode exactly h->length symbols, write them out and verify the stream
 * ends cleanly and the CRC matches. Adds the code bits consumed to *bits. */
static huff_status decode_payload(const cb_decoder *dec, const header_info *h,
                                  bit_reader *br, FILE *out, uint64_t *bits)
{
    unsigned char buf[IO_CHUNK];
    size_t fill = 0;
    uint32_t crc = 0;

    for (uint64_t done = 0; done < h->length; done++) {
        int sym = cb_decode(dec, br);
        if (sym < 0)
            return br->failed ? HUFF_E_IO : HUFF_E_CORRUPT;
        *bits += h->len[sym];
        buf[fill++] = (unsigned char)sym;
        if (fill == sizeof buf) {
            crc = crc32_update(crc, buf, fill);
            if (fwrite(buf, 1, fill, out) != fill)
                return HUFF_E_IO;
            fill = 0;
        }
    }
    crc = crc32_update(crc, buf, fill);
    if (fwrite(buf, 1, fill, out) != fill || fflush(out) != 0)
        return HUFF_E_IO;

    int end = br_at_clean_end(br);
    if (end < 0)
        return HUFF_E_IO;
    if (end == 0)
        return HUFF_E_CORRUPT;            /* trailing data or dirty padding */
    return crc == h->crc ? HUFF_OK : HUFF_E_CHECKSUM;
}

huff_status huff_decompress(FILE *in, FILE *out, huff_stats *stats)
{
    header_info h;
    huff_status st = read_header(in, &h);
    if (st != HUFF_OK)
        return st;

    cb_decoder dec;
    if (cb_decoder_init(&dec, h.len) != 0)
        return HUFF_E_CORRUPT;

    bit_reader *br = malloc(sizeof *br);
    if (!br)
        return HUFF_E_NOMEM;
    br_init(br, in);
    uint64_t bits = 0;
    st = decode_payload(&dec, &h, br, out, &bits);
    free(br);
    if (st != HUFF_OK)
        return st;

    if (stats) {
        uint64_t header_len = FIXED_HEADER + 2u * h.nsym;
        stats->original_bytes = h.length;
        stats->header_bytes = header_len;
        stats->compressed_bytes = header_len + (bits + 7) / 8;
        stats->payload_bits = bits;
        stats->distinct_symbols = h.nsym;
        stats->max_code_len = h.max_len;
    }
    return HUFF_OK;
}
