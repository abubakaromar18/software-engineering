// Package skiplist is the memtable's ordered map: one writer, any number of
// concurrent readers, and no locks.
//
// Nodes are never removed or changed after insertion. A node's own links are
// set before it is published with an atomic store, so a reader sees either all
// of a node or none of it.
package skiplist

import (
	"math/rand/v2"
	"sync/atomic"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

const (
	maxHeight = 12
	// branching is the inverse probability that a node reaches the next level.
	branching = 4
	// nodeOverhead approximates the memory of a node beyond its key and value.
	nodeOverhead = 96
)

type node struct {
	key   base.Key
	value []byte
	next  []atomic.Pointer[node] // one link per level the node appears on
}

// List is a sorted list of internal keys.
type List struct {
	head   *node
	height atomic.Int32
	size   atomic.Int64
}

// New returns an empty list.
func New() *List {
	l := &List{head: &node{next: make([]atomic.Pointer[node], maxHeight)}}
	l.height.Store(1)
	return l
}

// Size returns the approximate memory held, in bytes.
func (l *List) Size() int64 { return l.size.Load() }

// Insert adds an entry and keeps both slices. The key must not be present
// already. Only one goroutine may insert at a time.
func (l *List) Insert(key base.Key, value []byte) {
	var prev [maxHeight]*node
	l.findGE(key, &prev)

	height := 1
	for height < maxHeight && rand.IntN(branching) == 0 {
		height++
	}
	for level := int(l.height.Load()); level < height; level++ {
		prev[level] = l.head
	}
	if height > int(l.height.Load()) {
		// Readers that see this early just find nil links and step down.
		l.height.Store(int32(height))
	}

	n := &node{key: key, value: value, next: make([]atomic.Pointer[node], height)}
	for level := range height {
		n.next[level].Store(prev[level].next[level].Load())
		prev[level].next[level].Store(n)
	}
	l.size.Add(int64(len(key.User) + len(value) + nodeOverhead))
}

// findGE returns the first node at or after key. If prev is not nil, it is
// filled with the last node before key on each level in use.
func (l *List) findGE(key base.Key, prev *[maxHeight]*node) *node {
	n := l.head
	for level := int(l.height.Load()) - 1; ; level-- {
		next := n.next[level].Load()
		for next != nil && base.Compare(next.key, key) < 0 {
			n = next
			next = n.next[level].Load()
		}
		if prev != nil {
			prev[level] = n
		}
		if level == 0 {
			return next
		}
	}
}

// NewIterator returns an unpositioned iterator. Entries inserted while it is in
// use may or may not be seen.
func (l *List) NewIterator() base.Iterator { return &iterator{list: l} }

type iterator struct {
	list *List
	node *node
}

func (it *iterator) First()              { it.node = it.list.head.next[0].Load() }
func (it *iterator) SeekGE(key base.Key) { it.node = it.list.findGE(key, nil) }
func (it *iterator) Next()               { it.node = it.node.next[0].Load() }
func (it *iterator) Valid() bool         { return it.node != nil }
func (it *iterator) Key() base.Key       { return it.node.key }
func (it *iterator) Value() []byte       { return it.node.value }
func (it *iterator) Err() error          { return nil }
