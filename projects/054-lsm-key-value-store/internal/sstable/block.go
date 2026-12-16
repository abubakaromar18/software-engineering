package sstable

import (
	"encoding/binary"
	"sort"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

// A block is a run of entries followed by a restart array. Neighbouring keys
// share prefixes, so an entry stores only what differs from the previous key:
//
//	shared uvarint | unshared uvarint | value length uvarint | trailer u64 |
//	unshared key bytes | value
//
// Every restartInterval entries a key is stored in full. The offsets of those
// entries (u32 each, then their count) allow binary search within the block.
const restartInterval = 16

type blockBuilder struct {
	buf      []byte
	restarts []uint32
	count    int
	lastUser []byte
}

func (b *blockBuilder) add(key base.Key, value []byte) {
	shared := 0
	if b.count%restartInterval == 0 {
		b.restarts = append(b.restarts, uint32(len(b.buf)))
	} else {
		shared = commonPrefix(b.lastUser, key.User)
	}
	b.buf = binary.AppendUvarint(b.buf, uint64(shared))
	b.buf = binary.AppendUvarint(b.buf, uint64(len(key.User)-shared))
	b.buf = binary.AppendUvarint(b.buf, uint64(len(value)))
	b.buf = binary.LittleEndian.AppendUint64(b.buf, key.Trailer)
	b.buf = append(b.buf, key.User[shared:]...)
	b.buf = append(b.buf, value...)
	b.lastUser = append(b.lastUser[:0], key.User...)
	b.count++
}

func (b *blockBuilder) size() int { return len(b.buf) + 4*len(b.restarts) + 4 }

// finish returns the encoded block. It is valid until reset.
func (b *blockBuilder) finish() []byte {
	for _, r := range b.restarts {
		b.buf = binary.LittleEndian.AppendUint32(b.buf, r)
	}
	return binary.LittleEndian.AppendUint32(b.buf, uint32(len(b.restarts)))
}

func (b *blockBuilder) reset() {
	b.buf, b.restarts, b.count = b.buf[:0], b.restarts[:0], 0
}

func commonPrefix(a, b []byte) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// blockIter iterates over one encoded block. Checksums are verified when a
// block is read, but every length is still bounds-checked: a bug or a forged
// file must produce an error, never a panic.
type blockIter struct {
	entries  []byte
	restarts []byte
	next     int // offset of the entry after the current one
	user     []byte
	trailer  uint64
	value    []byte
	valid    bool
	err      error
}

func newBlockIter(block []byte) *blockIter {
	it := &blockIter{}
	if len(block) < 4 {
		it.fail()
		return it
	}
	count := uint64(binary.LittleEndian.Uint32(block[len(block)-4:]))
	if count == 0 || count*4 > uint64(len(block)-4) {
		it.fail()
		return it
	}
	split := len(block) - 4 - int(count)*4
	it.entries, it.restarts = block[:split], block[split:len(block)-4]
	return it
}

func (it *blockIter) fail() {
	it.valid = false
	it.err = base.Corruptf("malformed block")
}

func (it *blockIter) jumpToRestart(i int) {
	it.next = int(binary.LittleEndian.Uint32(it.restarts[i*4:]))
	it.user = it.user[:0]
}

func (it *blockIter) First() {
	if it.err != nil {
		return
	}
	it.jumpToRestart(0)
	it.Next()
}

// SeekGE binary-searches the restart points, then scans at most one interval.
func (it *blockIter) SeekGE(key base.Key) {
	if it.err != nil {
		return
	}
	after := sort.Search(len(it.restarts)/4, func(i int) bool {
		it.jumpToRestart(i)
		it.Next()
		return it.valid && base.Compare(it.Key(), key) >= 0
	})
	if it.err != nil {
		return
	}
	it.jumpToRestart(max(after-1, 0))
	for it.Next(); it.valid && base.Compare(it.Key(), key) < 0; {
		it.Next()
	}
}

func (it *blockIter) Next() {
	it.valid = false
	if it.err != nil || it.next == len(it.entries) {
		return
	}
	if it.next > len(it.entries) {
		it.fail()
		return
	}
	rest := it.entries[it.next:]
	var fields [3]uint64
	for i := range fields {
		v, n := binary.Uvarint(rest)
		if n <= 0 {
			it.fail()
			return
		}
		fields[i], rest = v, rest[n:]
	}
	shared, unshared, valueLen := fields[0], fields[1], fields[2]
	if len(rest) < 8 || shared > uint64(len(it.user)) {
		it.fail()
		return
	}
	it.trailer, rest = binary.LittleEndian.Uint64(rest), rest[8:]
	if unshared > uint64(len(rest)) || valueLen > uint64(len(rest))-unshared {
		it.fail()
		return
	}
	it.user = append(it.user[:shared], rest[:unshared]...)
	rest = rest[unshared:]
	it.value = rest[:valueLen:valueLen]
	it.next = len(it.entries) - len(rest) + int(valueLen)
	it.valid = true
}

func (it *blockIter) Valid() bool   { return it.valid }
func (it *blockIter) Key() base.Key { return base.Key{User: it.user, Trailer: it.trailer} }
func (it *blockIter) Value() []byte { return it.value }
func (it *blockIter) Err() error    { return it.err }
