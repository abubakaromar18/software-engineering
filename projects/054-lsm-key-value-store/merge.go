package lsm

import (
	"container/heap"
	"sort"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

// mergingIter merges sorted iterators with a heap. An error in any source ends
// the whole iteration: carrying on without that source could bring back deleted
// keys, or show old values as if they were current.
type mergingIter struct {
	sources []base.Iterator
	heap    iterHeap // the sources that are Valid
	err     error
}

func newMergingIter(sources []base.Iterator) *mergingIter {
	return &mergingIter{sources: sources, heap: make(iterHeap, 0, len(sources))}
}

func (m *mergingIter) First() {
	m.position(func(it base.Iterator) { it.First() })
}

func (m *mergingIter) SeekGE(key base.Key) {
	m.position(func(it base.Iterator) { it.SeekGE(key) })
}

func (m *mergingIter) position(move func(base.Iterator)) {
	m.heap, m.err = m.heap[:0], nil
	for _, it := range m.sources {
		move(it)
		if it.Valid() {
			m.heap = append(m.heap, it)
		} else if err := it.Err(); err != nil {
			m.err = err
			return
		}
	}
	heap.Init(&m.heap)
}

func (m *mergingIter) Next() {
	top := m.heap[0]
	top.Next()
	if top.Valid() {
		heap.Fix(&m.heap, 0)
		return
	}
	m.err = top.Err()
	heap.Pop(&m.heap)
}

func (m *mergingIter) Valid() bool   { return m.err == nil && len(m.heap) > 0 }
func (m *mergingIter) Key() base.Key { return m.heap[0].Key() }
func (m *mergingIter) Value() []byte { return m.heap[0].Value() }
func (m *mergingIter) Err() error    { return m.err }

type iterHeap []base.Iterator

func (h iterHeap) Len() int           { return len(h) }
func (h iterHeap) Less(i, j int) bool { return base.Compare(h[i].Key(), h[j].Key()) < 0 }
func (h iterHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *iterHeap) Push(x any)        { *h = append(*h, x.(base.Iterator)) }
func (h *iterHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

// levelIter concatenates the disjoint, sorted tables of one level, touching a
// table only when the iteration reaches it.
type levelIter struct {
	tables   []*table
	useCache bool
	pos      int
	current  base.Iterator
}

func (l *levelIter) open(pos int) bool {
	l.pos, l.current = pos, nil
	if pos >= len(l.tables) {
		return false
	}
	l.current = l.tables[pos].NewIterator(l.useCache)
	return true
}

func (l *levelIter) First() {
	if l.open(0) {
		l.current.First()
		l.settle()
	}
}

func (l *levelIter) SeekGE(key base.Key) {
	if l.open(firstTableEndingAtOrAfter(l.tables, key.User)) {
		l.current.SeekGE(key)
		l.settle()
	}
}

func (l *levelIter) Next() {
	l.current.Next()
	l.settle()
}

func (l *levelIter) settle() {
	for !l.current.Valid() && l.current.Err() == nil {
		if !l.open(l.pos + 1) {
			return
		}
		l.current.First()
	}
}

func (l *levelIter) Valid() bool   { return l.current != nil && l.current.Valid() }
func (l *levelIter) Key() base.Key { return l.current.Key() }
func (l *levelIter) Value() []byte { return l.current.Value() }
func (l *levelIter) Err() error {
	if l.current == nil {
		return nil
	}
	return l.current.Err()
}

// firstTableEndingAtOrAfter returns the index of the only table in a sorted,
// disjoint level that can contain user, or where the next larger keys start.
func firstTableEndingAtOrAfter(tables []*table, user []byte) int {
	return sort.Search(len(tables), func(i int) bool {
		return string(tables[i].meta.Largest) >= string(user)
	})
}
