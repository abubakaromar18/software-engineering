/*
 * codebook.h — building and decoding canonical Huffman codes.
 *
 * The pipeline is: frequencies -> code lengths (Huffman tree, length-limited)
 * -> canonical codes (encoder) or count/symbol tables (decoder). Only the
 * lengths travel in the file; codes are derived the same way on both sides.
 */
#ifndef CODEBOOK_H
#define CODEBOOK_H

#include <stdint.h>

#include "bitio.h"
#include "huff.h"

/* Compute optimal prefix-code lengths for `freq`, limited to `max_bits`
 * (8..32). Unused symbols get length 0; a lone symbol gets length 1.
 * Returns 0, or -1 if memory runs out. */
int cb_build_lengths(const uint64_t freq[HUFF_SYMBOLS], unsigned max_bits,
                     uint8_t len[HUFF_SYMBOLS]);

/* Kraft "slack" of a set of lengths, in units of 2^-max_bits:
 * 0 = complete code, > 0 = incomplete, < 0 = oversubscribed (invalid). */
int64_t cb_kraft_slack(const uint8_t len[HUFF_SYMBOLS], unsigned max_bits);

/* Assign canonical codes: shorter codes first, ties broken by symbol value.
 * Returns 0, or -1 if the lengths are oversubscribed or exceed max_bits. */
int cb_assign_codes(const uint8_t len[HUFF_SYMBOLS], unsigned max_bits,
                    uint32_t code[HUFF_SYMBOLS]);

/* Decoder tables in the style of zlib's "puff": how many codes exist at
 * each length, and the symbols sorted in canonical order. */
typedef struct {
    uint16_t count[HUFF_MAX_CODE_LEN + 1];
    uint16_t symbol[HUFF_SYMBOLS];
    unsigned nsym;
} cb_decoder;

/* Returns 0, or -1 if the lengths cannot describe a usable prefix code
 * (oversubscribed, too long, or incomplete with more than one symbol). */
int cb_decoder_init(cb_decoder *d, const uint8_t len[HUFF_SYMBOLS]);

#define CB_EOF     (-1)   /* stream ended in the middle of a code        */
#define CB_INVALID (-2)   /* bit pattern matches no code                 */

/* Decode one symbol (0..255) or return CB_EOF / CB_INVALID. */
int cb_decode(const cb_decoder *d, bit_reader *br);

#endif /* CODEBOOK_H */
