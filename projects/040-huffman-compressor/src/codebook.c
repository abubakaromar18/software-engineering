#include "codebook.h"

#include <assert.h>
#include <string.h>

#include "heap.h"

/* Tree nodes: ids 0..255 are leaves (byte values), 256.. are internal. */
#define MAX_NODES (2 * HUFF_SYMBOLS - 1)

/* Build an unrestricted Huffman tree over the non-zero weights and write
 * each leaf's depth into depth[]. Returns the deepest leaf, or -1 (no memory).
 * Requires at least two non-zero weights. */
static int huffman_depths(const uint64_t weight[HUFF_SYMBOLS],
                          unsigned depth[HUFF_SYMBOLS])
{
    uint32_t parent[MAX_NODES];
    min_heap heap;
    if (heap_init(&heap, HUFF_SYMBOLS) != 0)
        return -1;

    for (uint32_t s = 0; s < HUFF_SYMBOLS; s++)
        if (weight[s] > 0)
            heap_push(&heap, (heap_item){ weight[s], s });

    /* Repeatedly merge the two lightest subtrees. n leaves -> n-1 merges,
     * so the heap never grows past its initial size. */
    uint32_t next = HUFF_SYMBOLS;
    while (heap.size > 1) {
        heap_item a, b;
        heap_pop(&heap, &a);
        heap_pop(&heap, &b);
        parent[a.id] = parent[b.id] = next;
        heap_push(&heap, (heap_item){ a.weight + b.weight, next });
        next++;
    }
    uint32_t root = next - 1;
    heap_free(&heap);

    int deepest = 0;
    for (uint32_t s = 0; s < HUFF_SYMBOLS; s++) {
        depth[s] = 0;
        if (weight[s] == 0)
            continue;
        for (uint32_t id = s; id != root; id = parent[id])
            depth[s]++;
        if ((int)depth[s] > deepest)
            deepest = (int)depth[s];
    }
    return deepest;
}

/* Length limiting, after the JPEG standard (ITU T.81, Annex K.3).
 * count[l] is the number of leaves at depth l of a full binary tree. While
 * any leaf is deeper than max_bits, take two sibling leaves at the deepest
 * level i: their parent at i-1 becomes a leaf, and one leaf at a shallower
 * depth j < i-1 is split into two leaves at j+1. Both moves keep the Kraft
 * sum at exactly 1, so the code stays complete; each costs only a little
 * compression on the rare symbols involved. */
static void limit_depths(unsigned count[HUFF_SYMBOLS], unsigned deepest,
                         unsigned max_bits)
{
    for (unsigned i = deepest; i > max_bits; i--) {
        while (count[i] > 0) {
            unsigned j = i - 2;
            while (j > 0 && count[j] == 0)
                j--;
            assert(j > 0);    /* exists: 256 leaves fit at depth <= 8 */
            count[i] -= 2;
            count[i - 1] += 1;
            count[j + 1] += 2;
            count[j] -= 1;
        }
    }
}

int cb_build_lengths(const uint64_t freq[HUFF_SYMBOLS], unsigned max_bits,
                     uint8_t len[HUFF_SYMBOLS])
{
    assert(max_bits >= 8 && max_bits <= 32);
    memset(len, 0, HUFF_SYMBOLS);

    /* Symbols in use, most frequent first (ties: lower byte value first). */
    unsigned order[HUFF_SYMBOLS], used = 0;
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        if (freq[s] > 0)
            order[used++] = s;
    if (used == 0)
        return 0;
    if (used == 1) {          /* a zero-length code cannot be written */
        len[order[0]] = 1;
        return 0;
    }
    for (unsigned i = 1; i < used; i++) {     /* insertion sort, n <= 256 */
        unsigned s = order[i], k = i;
        while (k > 0 && freq[order[k - 1]] < freq[s]) {
            order[k] = order[k - 1];
            k--;
        }
        order[k] = s;
    }

    unsigned depth[HUFF_SYMBOLS];
    int deepest = huffman_depths(freq, depth);
    if (deepest < 0)
        return -1;

    /* Only the number of leaves per depth matters: handing the shortest
     * lengths to the most frequent symbols gives the same (optimal) cost as
     * the tree itself, and is what makes the limiter below possible. */
    unsigned count[HUFF_SYMBOLS] = { 0 };
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        if (freq[s] > 0)
            count[depth[s]]++;
    limit_depths(count, (unsigned)deepest, max_bits);

    unsigned next = 0;
    for (unsigned l = 1; l <= max_bits; l++)
        for (unsigned k = 0; k < count[l]; k++)
            len[order[next++]] = (uint8_t)l;
    return 0;
}

int64_t cb_kraft_slack(const uint8_t len[HUFF_SYMBOLS], unsigned max_bits)
{
    int64_t slack = INT64_C(1) << max_bits;
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        if (len[s] > 0)
            slack -= INT64_C(1) << (max_bits - (len[s] <= max_bits ? len[s] : max_bits));
    return slack;
}

int cb_assign_codes(const uint8_t len[HUFF_SYMBOLS], unsigned max_bits,
                    uint32_t code[HUFF_SYMBOLS])
{
    assert(max_bits <= 32);
    uint32_t count[33] = { 0 };
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++) {
        if (len[s] > max_bits)
            return -1;
        count[len[s]]++;
    }
    if (cb_kraft_slack(len, max_bits) < 0)
        return -1;

    /* First code of each length: codes of length L+1 start right after the
     * last code of length L, shifted left by one (RFC 1951, 3.2.2). */
    uint64_t next[34] = { 0 };
    uint64_t c = 0;
    count[0] = 0;
    for (unsigned bits = 1; bits <= max_bits; bits++) {
        c = (c + count[bits - 1]) << 1;
        next[bits] = c;
    }
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        code[s] = len[s] ? (uint32_t)next[len[s]]++ : 0;
    return 0;
}

int cb_decoder_init(cb_decoder *d, const uint8_t len[HUFF_SYMBOLS])
{
    memset(d, 0, sizeof *d);
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++) {
        if (len[s] > HUFF_MAX_CODE_LEN)
            return -1;
        if (len[s] > 0) {
            d->count[len[s]]++;
            d->nsym++;
        }
    }
    int64_t slack = cb_kraft_slack(len, HUFF_MAX_CODE_LEN);
    if (slack < 0)
        return -1;
    /* An incomplete code leaves bit patterns undefined; the encoder only
     * produces one for the single-symbol case. */
    if (slack > 0 && d->nsym > 1)
        return -1;

    uint16_t offset[HUFF_MAX_CODE_LEN + 2] = { 0 };
    for (unsigned l = 1; l <= HUFF_MAX_CODE_LEN; l++)
        offset[l + 1] = (uint16_t)(offset[l] + d->count[l]);
    for (unsigned s = 0; s < HUFF_SYMBOLS; s++)
        if (len[s] > 0)
            d->symbol[offset[len[s]]++] = (uint16_t)s;
    return 0;
}

int cb_decode(const cb_decoder *d, bit_reader *br)
{
    /* Canonical codes of one length are consecutive integers. After reading
     * `l` bits, `code` is a valid code of that length iff it lies in
     * [first, first + count[l]); otherwise extend by one bit. */
    int32_t code = 0, first = 0, index = 0;
    for (unsigned l = 1; l <= HUFF_MAX_CODE_LEN; l++) {
        int bit = br_bit(br);
        if (bit < 0)
            return CB_EOF;
        code |= bit;
        int32_t count = d->count[l];
        if (code - first < count)
            return d->symbol[index + (code - first)];
        index += count;
        first = (first + count) << 1;
        code <<= 1;
    }
    return CB_INVALID;
}
