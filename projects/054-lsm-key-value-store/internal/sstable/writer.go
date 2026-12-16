// Package sstable reads and writes sorted string tables: immutable files of
// internal keys in order.
//
//	data block ... data block | filter block | index block | footer
//
// The index maps the last key of each data block to its location. Every block
// is followed by a CRC-32C of its contents and its offset, which also catches
// an intact block that was written to the wrong place. The footer has a fixed
// size and locates the filter and the index.
package sstable

import (
	"bufio"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"slices"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/bloom"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

const (
	magic         = uint64(0x4c534d5441424c45) // "LSMTABLE"
	formatVersion = 1
	checksumSize  = 4
	footerSize    = 5*8 + 4 + 4 + 8
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func blockCRC(block []byte, offset uint64) uint32 {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], offset)
	return crc32.Update(crc32.Checksum(block, castagnoli), castagnoli, b[:])
}

// handle locates a block, not counting its checksum.
type handle struct{ offset, length uint64 }

// WriterOptions tune the layout of a table.
type WriterOptions struct {
	BlockSize       int
	BloomBitsPerKey int // no filter if not positive
}

// Summary describes a finished table.
type Summary struct {
	Size              uint64
	Smallest, Largest []byte // user keys
	Entries           uint64
	Tombstones        uint64
}

// Writer builds a table from entries added in order.
type Writer struct {
	out     *bufio.Writer
	opts    WriterOptions
	offset  uint64
	data    blockBuilder
	index   blockBuilder
	hashes  []uint64
	last    base.Key
	summary Summary
}

// NewWriter writes a table to f, which the caller must sync and close.
func NewWriter(f vfs.File, opts WriterOptions) *Writer {
	return &Writer{out: bufio.NewWriterSize(f, 64<<10), opts: opts}
}

// EstimatedSize returns how large the table is so far, without its metadata.
func (w *Writer) EstimatedSize() uint64 { return w.offset + uint64(len(w.data.buf)) }

// Add appends an entry. Keys must be strictly increasing.
func (w *Writer) Add(key base.Key, value []byte) error {
	newUser := true
	if w.summary.Entries > 0 {
		if base.Compare(w.last, key) >= 0 {
			return errors.New("sstable: keys added out of order")
		}
		newUser = !slices.Equal(w.last.User, key.User)
	} else {
		w.summary.Smallest = slices.Clone(key.User)
	}
	if newUser && w.opts.BloomBitsPerKey > 0 {
		w.hashes = append(w.hashes, bloom.Hash(key.User))
	}
	w.data.add(key, value)
	w.last = base.Key{User: append(w.last.User[:0], key.User...), Trailer: key.Trailer}
	w.summary.Entries++
	if key.Kind() == base.KindDelete {
		w.summary.Tombstones++
	}
	if w.data.size() >= w.opts.BlockSize {
		return w.finishDataBlock()
	}
	return nil
}

func (w *Writer) finishDataBlock() error {
	h, err := w.writeBlock(w.data.finish())
	if err != nil {
		return err
	}
	w.data.reset()
	location := binary.AppendUvarint(nil, h.offset)
	location = binary.AppendUvarint(location, h.length)
	w.index.add(w.last, location)
	return nil
}

func (w *Writer) writeBlock(block []byte) (handle, error) {
	h := handle{w.offset, uint64(len(block))}
	if _, err := w.out.Write(block); err != nil {
		return handle{}, err
	}
	var sum [checksumSize]byte
	binary.LittleEndian.PutUint32(sum[:], blockCRC(block, h.offset))
	if _, err := w.out.Write(sum[:]); err != nil {
		return handle{}, err
	}
	w.offset += h.length + checksumSize
	return h, nil
}

// Finish writes the filter, index and footer. The table must not be empty.
func (w *Writer) Finish() (Summary, error) {
	if w.summary.Entries == 0 {
		return Summary{}, errors.New("sstable: table has no entries")
	}
	if w.data.count > 0 {
		if err := w.finishDataBlock(); err != nil {
			return Summary{}, err
		}
	}
	var encodedFilter []byte
	if len(w.hashes) > 0 {
		encodedFilter = bloom.Build(w.hashes, w.opts.BloomBitsPerKey)
	}
	filter, err := w.writeBlock(encodedFilter)
	if err != nil {
		return Summary{}, err
	}
	index, err := w.writeBlock(w.index.finish())
	if err != nil {
		return Summary{}, err
	}

	footer := make([]byte, 0, footerSize)
	for _, v := range []uint64{filter.offset, filter.length, index.offset, index.length, w.summary.Entries} {
		footer = binary.LittleEndian.AppendUint64(footer, v)
	}
	footer = binary.LittleEndian.AppendUint32(footer, formatVersion)
	footer = binary.LittleEndian.AppendUint32(footer, crc32.Checksum(footer, castagnoli))
	footer = binary.LittleEndian.AppendUint64(footer, magic)
	if _, err := w.out.Write(footer); err != nil {
		return Summary{}, err
	}
	if err := w.out.Flush(); err != nil {
		return Summary{}, err
	}
	w.summary.Size = w.offset + footerSize
	w.summary.Largest = slices.Clone(w.last.User)
	return w.summary, nil
}
