package sstable

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"slices"
	"sort"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/bloom"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/cache"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

// Reader reads one table. It is safe for concurrent use. The index and filter
// stay in memory; data blocks go through the shared cache.
type Reader struct {
	f       vfs.File
	num     uint64
	cache   *cache.Cache
	filter  bloom.Filter
	index   []indexEntry
	entries uint64
	// dataEnd is where the data blocks stop and the metadata starts.
	dataEnd uint64
}

type indexEntry struct {
	last  base.Key // last key in the block
	block handle
}

// NewReader opens the table in f, whose file number is num. On success the
// reader owns f.
func NewReader(f vfs.File, num uint64, c *cache.Cache) (*Reader, error) {
	size, err := f.Size()
	if err != nil {
		return nil, err
	}
	r := &Reader{f: f, num: num, cache: c}
	if size < footerSize {
		return nil, r.corruptf("file of %d bytes is too short", size)
	}
	footer := make([]byte, footerSize)
	if err := r.readAt(footer, uint64(size)-footerSize); err != nil {
		return nil, err
	}
	u64 := func(i int) uint64 { return binary.LittleEndian.Uint64(footer[i*8:]) }
	version := binary.LittleEndian.Uint32(footer[40:])
	switch {
	case binary.LittleEndian.Uint64(footer[48:]) != magic:
		return nil, r.corruptf("bad magic number")
	case crc32.Checksum(footer[:44], castagnoli) != binary.LittleEndian.Uint32(footer[44:]):
		return nil, r.corruptf("footer checksum mismatch")
	case version != formatVersion:
		return nil, fmt.Errorf("table %06d: unsupported format version %d", num, version)
	}
	r.entries = u64(4)

	limit := uint64(size) - footerSize
	filterHandle, indexHandle := handle{u64(0), u64(1)}, handle{u64(2), u64(3)}
	r.dataEnd = filterHandle.offset
	filter, err := r.readBlock(filterHandle, limit)
	if err != nil {
		return nil, err
	}
	r.filter = filter
	index, err := r.readBlock(indexHandle, limit)
	if err != nil {
		return nil, err
	}
	return r, r.parseIndex(index)
}

func (r *Reader) parseIndex(block []byte) error {
	it := newBlockIter(block)
	for it.First(); it.Valid(); it.Next() {
		offset, n := binary.Uvarint(it.Value())
		if n <= 0 {
			return r.corruptf("malformed index")
		}
		length, m := binary.Uvarint(it.Value()[n:])
		if m <= 0 {
			return r.corruptf("malformed index")
		}
		key := it.Key()
		key.User = slices.Clone(key.User)
		r.index = append(r.index, indexEntry{key, handle{offset, length}})
	}
	return it.Err()
}

func (r *Reader) corruptf(format string, args ...any) error {
	return base.Corruptf("table %06d: %s", r.num, fmt.Sprintf(format, args...))
}

func (r *Reader) readAt(p []byte, offset uint64) error {
	if n, err := r.f.ReadAt(p, int64(offset)); n < len(p) {
		return fmt.Errorf("table %06d: read at %d: %w", r.num, offset, err)
	}
	return nil
}

// readBlock reads and verifies a block that must end before limit.
func (r *Reader) readBlock(h handle, limit uint64) ([]byte, error) {
	if h.offset > limit || h.length > limit-h.offset || limit-h.offset-h.length < checksumSize {
		return nil, r.corruptf("block at %d is out of bounds", h.offset)
	}
	buf := make([]byte, h.length+checksumSize)
	if err := r.readAt(buf, h.offset); err != nil {
		return nil, err
	}
	block := buf[:h.length:h.length]
	if blockCRC(block, h.offset) != binary.LittleEndian.Uint32(buf[h.length:]) {
		return nil, r.corruptf("block at %d: checksum mismatch", h.offset)
	}
	return block, nil
}

func (r *Reader) dataBlock(h handle, useCache bool) ([]byte, error) {
	if !useCache {
		return r.readBlock(h, r.dataEnd)
	}
	key := cache.Key{File: r.num, Offset: h.offset}
	if block, ok := r.cache.Get(key); ok {
		return block, nil
	}
	block, err := r.readBlock(h, r.dataEnd)
	if err == nil {
		r.cache.Put(key, block)
	}
	return block, err
}

// MayContain consults the Bloom filter. False means the key is not here.
func (r *Reader) MayContain(hash uint64) bool { return r.filter.MayContain(hash) }

// Get finds the newest version of key.User at or below the sequence number in
// key, which should come from base.SeekKey.
func (r *Reader) Get(key base.Key) (value []byte, kind base.Kind, found bool, err error) {
	it := r.NewIterator(true)
	it.SeekGE(key)
	if !it.Valid() {
		return nil, 0, false, it.Err()
	}
	if got := it.Key(); bytes.Equal(got.User, key.User) {
		return it.Value(), got.Kind(), true, nil
	}
	return nil, 0, false, nil
}

// Entries returns the number of entries the footer claims.
func (r *Reader) Entries() uint64 { return r.entries }

// Close closes the file.
func (r *Reader) Close() error { return r.f.Close() }

// NewIterator returns an iterator over the whole table. Bulk readers pass
// useCache=false, so that a compaction does not evict the working set.
func (r *Reader) NewIterator(useCache bool) base.Iterator {
	return &tableIter{r: r, useCache: useCache}
}

// tableIter walks the index, with a blockIter on the current data block.
type tableIter struct {
	r        *Reader
	useCache bool
	pos      int // index of the current block
	block    *blockIter
	err      error
}

// load opens block pos. Past the last block the iterator becomes invalid.
func (it *tableIter) load(pos int) bool {
	it.pos, it.block = pos, nil
	if pos >= len(it.r.index) {
		return false
	}
	block, err := it.r.dataBlock(it.r.index[pos].block, it.useCache)
	if err != nil {
		it.err = err
		return false
	}
	it.block = newBlockIter(block)
	return true
}

func (it *tableIter) First() {
	it.err = nil
	if it.load(0) {
		it.block.First()
		it.settle()
	}
}

func (it *tableIter) SeekGE(key base.Key) {
	it.err = nil
	pos := sort.Search(len(it.r.index), func(i int) bool {
		return base.Compare(it.r.index[i].last, key) >= 0
	})
	if it.load(pos) {
		it.block.SeekGE(key)
		it.settle()
	}
}

func (it *tableIter) Next() {
	it.block.Next()
	it.settle()
}

// settle moves on to the next block when the current one is exhausted.
func (it *tableIter) settle() {
	for !it.block.Valid() {
		if err := it.block.Err(); err != nil {
			it.err, it.block = fmt.Errorf("table %06d: %w", it.r.num, err), nil
			return
		}
		if !it.load(it.pos + 1) {
			return
		}
		it.block.First()
	}
}

func (it *tableIter) Valid() bool   { return it.block != nil && it.block.Valid() }
func (it *tableIter) Key() base.Key { return it.block.Key() }
func (it *tableIter) Value() []byte { return it.block.Value() }
func (it *tableIter) Err() error    { return it.err }
