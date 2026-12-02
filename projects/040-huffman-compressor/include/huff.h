/*
 * huff.h — public API of the Huffman compressor library.
 *
 * The library compresses a byte stream with a static (two-pass) canonical
 * Huffman code and wraps it in a small self-describing container:
 *
 *   offset  size        field
 *   0       4           magic "HUFZ"
 *   4       1           format version (1)
 *   5       1           flags (must be 0)
 *   6       8           original length, little-endian u64
 *   14      4           CRC-32 of the original data, little-endian u32
 *   18      2           number of coded symbols N (0..256), little-endian u16
 *   20      2*N         (symbol, code length) pairs
 *   20+2N   ...         Huffman bitstream, MSB-first, zero-padded to a byte
 *
 * Only code lengths are stored; both sides rebuild identical canonical codes
 * from them, which keeps the header small and the format unambiguous.
 */
#ifndef HUFF_H
#define HUFF_H

#include <stdint.h>
#include <stdio.h>

#define HUFF_SYMBOLS 256

/* Longest code the encoder will emit. Lengths are limited so codes always
 * fit comfortably in a 32-bit word and decoder tables stay small. */
#define HUFF_MAX_CODE_LEN 24

typedef enum {
    HUFF_OK = 0,
    HUFF_E_IO,       /* a read or write on a FILE* failed               */
    HUFF_E_NOMEM,    /* allocation failed                               */
    HUFF_E_SEEK,     /* compress needs a seekable input (two passes)    */
    HUFF_E_FORMAT,   /* not a huff stream, bad version or bad header    */
    HUFF_E_CORRUPT,  /* bitstream truncated, invalid, or trailing data  */
    HUFF_E_CHECKSUM  /* decoded cleanly but the CRC-32 does not match   */
} huff_status;

/* Figures reported by compress/decompress; any pointer may be NULL. */
typedef struct {
    uint64_t original_bytes;   /* uncompressed size                     */
    uint64_t compressed_bytes; /* container size, header included       */
    uint64_t header_bytes;     /* fixed header + symbol table           */
    uint64_t payload_bits;     /* Huffman bits before byte padding      */
    unsigned distinct_symbols; /* byte values that occur in the input   */
    unsigned max_code_len;     /* longest code in the table             */
} huff_stats;

/* Frequency and code table for one input, as used by the encoder. */
typedef struct {
    uint64_t total;                  /* number of input bytes           */
    uint64_t freq[HUFF_SYMBOLS];     /* occurrences of each byte value  */
    uint8_t  len[HUFF_SYMBOLS];      /* code length in bits, 0 = unused */
    uint32_t code[HUFF_SYMBOLS];     /* canonical code, right-aligned   */
} huff_table;

/* Compress all remaining bytes of `in` to `out`. `in` must be seekable
 * because the data is read twice (count, then encode). */
huff_status huff_compress(FILE *in, FILE *out, huff_stats *stats);

/* Decompress one container from `in` to `out`. On any error some output
 * may already have been written; callers should discard it. */
huff_status huff_decompress(FILE *in, FILE *out, huff_stats *stats);

/* Read `in` to EOF and build the code table the encoder would use. */
huff_status huff_analyze(FILE *in, huff_table *table);

const char *huff_strerror(huff_status status);

#endif /* HUFF_H */
