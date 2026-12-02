/*
 * heap.h — fixed-capacity binary min-heap used as the Huffman priority queue.
 *
 * Items are ordered by weight, then by id. The id tie-break makes tree
 * construction fully deterministic, so the same input always produces the
 * same code lengths (and therefore byte-identical output) on any platform.
 */
#ifndef HEAP_H
#define HEAP_H

#include <stddef.h>
#include <stdint.h>

typedef struct {
    uint64_t weight;
    uint32_t id;
} heap_item;

typedef struct {
    heap_item *items;
    size_t size;
    size_t cap;
} min_heap;

int  heap_init(min_heap *h, size_t capacity);   /* 0 or -1 (no memory) */
void heap_free(min_heap *h);
int  heap_push(min_heap *h, heap_item item);    /* 0 or -1 (full)      */
int  heap_pop(min_heap *h, heap_item *out);     /* 0 or -1 (empty)     */

#endif /* HEAP_H */
