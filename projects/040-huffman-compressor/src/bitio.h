/*
 * bitio.h — buffered bit-level I/O over stdio streams.
 *
 * Bits are packed MSB-first: the first bit written becomes the high bit of
 * the first byte. Canonical Huffman codes are written most-significant bit
 * first, so the decoder can walk them one bit at a time in the same order.
 */
#ifndef BITIO_H
#define BITIO_H

#include <stdint.h>
#include <stdio.h>

#define BITIO_BUFSZ 8192

typedef struct {
    FILE *fp;
    unsigned char buf[BITIO_BUFSZ];
    size_t pos;          /* bytes pending in buf                       */
    uint64_t acc;        /* bits not yet forming a whole byte          */
    unsigned nbits;      /* number of valid bits in acc (0..7 at rest) */
    uint64_t bytes_out;  /* bytes successfully handed to fwrite        */
    int failed;          /* sticky: a write failed                     */
} bit_writer;

void bw_init(bit_writer *w, FILE *fp);

/* Append the low `len` bits of `value`, MSB first. 0 <= len <= 32.
 * Write errors are sticky and reported by bw_finish(). */
void bw_put(bit_writer *w, uint32_t value, unsigned len);

/* Pad the last byte with zero bits and flush. Returns 0 or -1 on error. */
int bw_finish(bit_writer *w);

typedef struct {
    FILE *fp;
    unsigned char buf[BITIO_BUFSZ];
    size_t len, pos;     /* filled bytes / next unread byte in buf     */
    unsigned cur;        /* byte currently being consumed              */
    unsigned nleft;      /* unread bits left in cur                    */
    int failed;          /* sticky: a read failed (not plain EOF)      */
} bit_reader;

void br_init(bit_reader *r, FILE *fp);

/* Next bit (0 or 1), or -1 at end of stream or on read error. */
int br_bit(bit_reader *r);

/* After the last expected bit: returns 1 if the stream ends here and the
 * padding bits of the current byte are all zero, 0 if anything else
 * follows, or -1 on read error. */
int br_at_clean_end(bit_reader *r);

#endif /* BITIO_H */
