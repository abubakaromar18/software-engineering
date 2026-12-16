package lsm

import (
	"encoding/binary"
	"fmt"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
)

// Limits on the size of a single write.
const (
	MaxKeySize   = 64 << 10
	MaxValueSize = 64 << 20
	MaxBatchSize = 256 << 20
)

// Batch collects writes that are applied atomically by DB.Write: after a crash
// either all of them are present or none. Later operations on a key win. The
// zero value is an empty batch. A Batch is not safe for concurrent use.
type Batch struct {
	// ops is the encoded form that goes to the write-ahead log as is:
	//	kind u8 | key length uvarint | key [| value length uvarint | value]
	ops   []byte
	count uint32
	err   error // first invalid operation, reported by Write
}

// Put adds a write of key. Both slices are copied.
func (b *Batch) Put(key, value []byte) {
	if len(value) > MaxValueSize {
		b.fail(fmt.Errorf("%w: value of %d bytes", ErrTooLarge, len(value)))
		return
	}
	if b.start(base.KindSet, key) {
		b.ops = binary.AppendUvarint(b.ops, uint64(len(value)))
		b.ops = append(b.ops, value...)
	}
}

// Delete adds a deletion of key. Deleting a missing key is not an error.
func (b *Batch) Delete(key []byte) { b.start(base.KindDelete, key) }

func (b *Batch) start(kind base.Kind, key []byte) bool {
	if len(key) > MaxKeySize {
		b.fail(fmt.Errorf("%w: key of %d bytes", ErrTooLarge, len(key)))
		return false
	}
	b.ops = append(b.ops, byte(kind))
	b.ops = binary.AppendUvarint(b.ops, uint64(len(key)))
	b.ops = append(b.ops, key...)
	b.count++
	return true
}

func (b *Batch) fail(err error) {
	if b.err == nil {
		b.err = err
	}
}

// Len returns the number of operations.
func (b *Batch) Len() int { return int(b.count) }

// Reset empties the batch for reuse.
func (b *Batch) Reset() { *b = Batch{ops: b.ops[:0]} }

func (b *Batch) validate() error {
	if b.err != nil {
		return b.err
	}
	if len(b.ops) > MaxBatchSize {
		return fmt.Errorf("%w: batch of %d bytes", ErrTooLarge, len(b.ops))
	}
	return nil
}

// A log record holds the operations of one or more batches committed together:
//
//	first sequence number u64 | operation count u32 | operations
//
// Each operation uses one sequence number, in order.
const logRecordHeader = 12

func encodeLogRecord(firstSeq uint64, batches []*Batch) (record []byte, count uint32) {
	size := logRecordHeader
	for _, b := range batches {
		size += len(b.ops)
		count += b.count
	}
	record = make([]byte, 0, size)
	record = binary.LittleEndian.AppendUint64(record, firstSeq)
	record = binary.LittleEndian.AppendUint32(record, count)
	for _, b := range batches {
		record = append(record, b.ops...)
	}
	return record, count
}

// decodeLogRecord calls apply for each operation. Keys and values alias record.
func decodeLogRecord(record []byte, apply func(key base.Key, value []byte)) (firstSeq uint64, count uint32, err error) {
	malformed := base.Corruptf("malformed log record")
	if len(record) < logRecordHeader {
		return 0, 0, malformed
	}
	firstSeq = binary.LittleEndian.Uint64(record)
	count = binary.LittleEndian.Uint32(record[8:])
	rest := record[logRecordHeader:]
	for i := range uint64(count) {
		if len(rest) == 0 {
			return 0, 0, malformed
		}
		kind := base.Kind(rest[0])
		if kind != base.KindSet && kind != base.KindDelete {
			return 0, 0, malformed
		}
		var key, value []byte
		var ok bool
		if key, rest, ok = cutBytes(rest[1:]); !ok {
			return 0, 0, malformed
		}
		if kind == base.KindSet {
			if value, rest, ok = cutBytes(rest); !ok {
				return 0, 0, malformed
			}
		}
		apply(base.MakeKey(key, firstSeq+i, kind), value)
	}
	if len(rest) != 0 {
		return 0, 0, malformed
	}
	return firstSeq, count, nil
}

// cutBytes splits a length-prefixed byte string off the front of p.
func cutBytes(p []byte) (b, rest []byte, ok bool) {
	length, n := binary.Uvarint(p)
	if n <= 0 || length > uint64(len(p)-n) {
		return nil, nil, false
	}
	end := n + int(length)
	return p[n:end:end], p[end:], true
}
