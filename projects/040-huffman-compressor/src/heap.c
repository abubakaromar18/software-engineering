#include "heap.h"

#include <stdlib.h>

static int less(heap_item a, heap_item b)
{
    return a.weight < b.weight || (a.weight == b.weight && a.id < b.id);
}

int heap_init(min_heap *h, size_t capacity)
{
    h->items = malloc(capacity * sizeof *h->items);
    h->size = 0;
    h->cap = h->items ? capacity : 0;
    return h->items ? 0 : -1;
}

void heap_free(min_heap *h)
{
    free(h->items);
    h->items = NULL;
    h->size = h->cap = 0;
}

int heap_push(min_heap *h, heap_item item)
{
    if (h->size == h->cap)
        return -1;
    size_t i = h->size++;
    while (i > 0) {                       /* sift up */
        size_t parent = (i - 1) / 2;
        if (!less(item, h->items[parent]))
            break;
        h->items[i] = h->items[parent];
        i = parent;
    }
    h->items[i] = item;
    return 0;
}

int heap_pop(min_heap *h, heap_item *out)
{
    if (h->size == 0)
        return -1;
    *out = h->items[0];
    heap_item last = h->items[--h->size];
    size_t i = 0;
    for (;;) {                            /* sift down */
        size_t child = 2 * i + 1;
        if (child >= h->size)
            break;
        if (child + 1 < h->size && less(h->items[child + 1], h->items[child]))
            child++;
        if (!less(h->items[child], last))
            break;
        h->items[i] = h->items[child];
        i = child;
    }
    if (h->size > 0)
        h->items[i] = last;
    return 0;
}
