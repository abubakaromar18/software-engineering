#include "bitio.h"

#include <assert.h>
#include <string.h>

void bw_init(bit_writer *w, FILE *fp)
{
    memset(w, 0, sizeof *w);
    w->fp = fp;
}

/* Hand the byte buffer to stdio. After a failure we keep accepting bits but
 * drop them, so callers only need to check once, in bw_finish(). */
static void bw_drain(bit_writer *w)
{
    if (w->pos > 0 && !w->failed) {
        if (fwrite(w->buf, 1, w->pos, w->fp) != w->pos)
            w->failed = 1;
        else
            w->bytes_out += w->pos;
    }
    w->pos = 0;
}

void bw_put(bit_writer *w, uint32_t value, unsigned len)
{
    assert(len <= 32);
    /* acc holds < 8 bits at rest, so acc << 32 still fits in 64 bits. */
    w->acc = (w->acc << len) | (value & ((UINT64_C(1) << len) - 1));
    w->nbits += len;
    while (w->nbits >= 8) {
        w->nbits -= 8;
        w->buf[w->pos++] = (unsigned char)(w->acc >> w->nbits);
        if (w->pos == BITIO_BUFSZ)
            bw_drain(w);
    }
    w->acc &= (UINT64_C(1) << w->nbits) - 1;
}

int bw_finish(bit_writer *w)
{
    if (w->nbits > 0)
        bw_put(w, 0, 8 - w->nbits);
    bw_drain(w);
    return w->failed ? -1 : 0;
}

void br_init(bit_reader *r, FILE *fp)
{
    memset(r, 0, sizeof *r);
    r->fp = fp;
}

/* Returns 0 if at least one byte is now buffered, -1 at EOF or error. */
static int br_refill(bit_reader *r)
{
    r->pos = 0;
    r->len = fread(r->buf, 1, BITIO_BUFSZ, r->fp);
    if (r->len == 0) {
        if (ferror(r->fp))
            r->failed = 1;
        return -1;
    }
    return 0;
}

int br_bit(bit_reader *r)
{
    if (r->nleft == 0) {
        if (r->pos == r->len && br_refill(r) != 0)
            return -1;
        r->cur = r->buf[r->pos++];
        r->nleft = 8;
    }
    r->nleft--;
    return (int)((r->cur >> r->nleft) & 1u);
}

int br_at_clean_end(bit_reader *r)
{
    if ((r->cur & ((1u << r->nleft) - 1u)) != 0)
        return 0;                       /* non-zero padding bits */
    if (r->pos < r->len)
        return 0;                       /* buffered trailing bytes */
    if (br_refill(r) == 0)
        return 0;                       /* more bytes in the file */
    return r->failed ? -1 : 1;
}
