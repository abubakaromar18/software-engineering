// Package record implements the checksummed, append-only log format shared by
// the write-ahead log and the manifest.
//
// Each record is a 12-byte header followed by its payload:
//
//	payload CRC  u32
//	length       u32   the top bit is the "prefix durable" flag
//	header CRC   u32   covers the 8 bytes above, the file number and the offset
//
// The interesting problem in log recovery is telling a torn tail (expected
// after a crash, safe to drop) from damage to acknowledged data (must be
// reported). The prefix-durable flag settles it. The writer sets it only when
// everything before the record had already been fsynced. So if a damaged record
// is followed by a flagged one, the damaged bytes were once safely on disk and
// have since rotted: that is corruption. Otherwise it is a torn tail.
//
// Mixing the file number and offset into the header CRC makes a header valid in
// exactly one place, so log bytes stored inside a value are never mistaken for
// a record.
package record

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"

	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/base"
	"github.com/abubakaromar18/software-engineering/projects/054-lsm-key-value-store/internal/vfs"
)

const (
	headerSize  = 12
	durableFlag = 1 << 31

	// MaxPayload is the largest payload a single record can hold.
	MaxPayload = durableFlag - 1
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// Writer appends records to a file. It is not safe for concurrent use.
type Writer struct {
	f      vfs.File
	num    uint64
	offset uint64
	synced uint64
	buf    []byte
}

// NewWriter writes to f, which must be empty. num is the file's number.
func NewWriter(f vfs.File, num uint64) *Writer {
	return &Writer{f: f, num: num}
}

// Append writes one record. It is durable only after a successful Sync. After
// any error the end of the file is undefined, so the writer must be abandoned.
func (w *Writer) Append(payload []byte) error {
	if len(payload) > MaxPayload {
		return fmt.Errorf("record: payload of %d bytes is too large", len(payload))
	}
	length := uint32(len(payload))
	if w.synced == w.offset {
		length |= durableFlag
	}
	w.buf = w.buf[:0]
	w.buf = binary.LittleEndian.AppendUint32(w.buf, crc32.Checksum(payload, castagnoli))
	w.buf = binary.LittleEndian.AppendUint32(w.buf, length)
	w.buf = binary.LittleEndian.AppendUint32(w.buf, headerCRC(w.buf, w.num, w.offset))
	w.buf = append(w.buf, payload...)
	if _, err := w.f.Write(w.buf); err != nil {
		return err
	}
	w.offset += uint64(len(w.buf))
	return nil
}

// Sync makes every appended record durable.
func (w *Writer) Sync() error {
	if w.synced == w.offset {
		return nil
	}
	if err := w.f.Sync(); err != nil {
		return err
	}
	w.synced = w.offset
	return nil
}

// Size returns the number of bytes appended so far.
func (w *Writer) Size() uint64 { return w.offset }

// Close closes the file without syncing it.
func (w *Writer) Close() error { return w.f.Close() }

// Replay calls fn for each record in data, the contents of log file num. It
// stops at a torn tail and returns how many bytes that tail held. Payloads
// alias data. Damage to bytes that had been durable yields ErrCorrupt.
func Replay(data []byte, num uint64, fn func(payload []byte) error) (torn int, err error) {
	for off := 0; off < len(data); {
		payload, ok := decode(data, num, off)
		if !ok {
			if at, found := findDurableHeader(data, num, off+1); found {
				return 0, base.Corruptf("log %06d: record at offset %d is damaged, but was durable when the one at %d was written", num, off, at)
			}
			return len(data) - off, nil
		}
		if err := fn(payload); err != nil {
			return 0, err
		}
		off += headerSize + len(payload)
	}
	return 0, nil
}

func decode(data []byte, num uint64, off int) (payload []byte, ok bool) {
	_, length, ok := decodeHeader(data, num, off)
	if !ok || length > len(data)-off-headerSize {
		return nil, false
	}
	start := off + headerSize
	payload = data[start : start+length : start+length]
	return payload, crc32.Checksum(payload, castagnoli) == binary.LittleEndian.Uint32(data[off:])
}

func decodeHeader(data []byte, num uint64, off int) (durable bool, length int, ok bool) {
	if len(data)-off < headerSize {
		return false, 0, false
	}
	h := data[off : off+headerSize]
	if headerCRC(h[:8], num, uint64(off)) != binary.LittleEndian.Uint32(h[8:]) {
		return false, 0, false
	}
	word := binary.LittleEndian.Uint32(h[4:])
	return word&durableFlag != 0, int(word &^ durableFlag), true
}

// findDurableHeader looks for an intact header, at from or later, that vouches
// for the bytes before it. The damaged record's length cannot be trusted, so
// every offset is tried.
func findDurableHeader(data []byte, num uint64, from int) (int, bool) {
	for off := from; off <= len(data)-headerSize; off++ {
		if durable, _, ok := decodeHeader(data, num, off); ok && durable {
			return off, true
		}
	}
	return 0, false
}

func headerCRC(first8 []byte, num, offset uint64) uint32 {
	var b [24]byte
	copy(b[:8], first8)
	binary.LittleEndian.PutUint64(b[8:], num)
	binary.LittleEndian.PutUint64(b[16:], offset)
	return crc32.Checksum(b[:], castagnoli)
}
