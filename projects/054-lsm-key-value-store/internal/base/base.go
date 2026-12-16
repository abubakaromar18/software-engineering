// Package base holds the vocabulary shared by every layer of the store: the
// internal key and its ordering, the iterator contract and the corruption error.
package base

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
)

// ErrCorrupt is wrapped by every error that reports damaged on-disk data.
var ErrCorrupt = errors.New("lsm: corrupt data")

// Corruptf returns an error that wraps ErrCorrupt.
func Corruptf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCorrupt, fmt.Sprintf(format, args...))
}

// Kind says what a versioned entry does to its user key.
type Kind uint8

// The kinds are part of the file format; do not renumber them.
const (
	KindDelete Kind = 0 // a tombstone, hiding every older version
	KindSet    Kind = 1

	// kindSeek sorts before any real kind at the same sequence number.
	kindSeek Kind = 0xff
)

// MaxSeq is the largest sequence number: the kind takes the low byte of a trailer.
const MaxSeq uint64 = 1<<56 - 1

// Key is an internal key: one version of a user key. Trailer packs the sequence
// number (high 56 bits) and the Kind (low 8 bits).
type Key struct {
	User    []byte
	Trailer uint64
}

// MakeKey builds the internal key for one write.
func MakeKey(user []byte, seq uint64, kind Kind) Key {
	return Key{User: user, Trailer: seq<<8 | uint64(kind)}
}

// SeekKey returns a key that sorts immediately before the newest version of
// user that is visible at seq.
func SeekKey(user []byte, seq uint64) Key {
	return MakeKey(user, seq, kindSeek)
}

// Seq returns the sequence number of the write.
func (k Key) Seq() uint64 { return k.Trailer >> 8 }

// Kind returns what the write did.
func (k Key) Kind() Kind { return Kind(k.Trailer & 0xff) }

// Compare orders by user key ascending, then by sequence number descending, so
// a forward scan meets the newest version of each user key first.
func Compare(a, b Key) int {
	if c := bytes.Compare(a.User, b.User); c != 0 {
		return c
	}
	return cmp.Compare(b.Trailer, a.Trailer)
}

// Iterator walks internal keys in Compare order. It starts unpositioned: call
// First or SeekGE before anything else.
//
// Key().User is only valid until the next call that moves the iterator. Value
// remains valid afterwards, but must not be modified. When Valid is false,
// callers must check Err: an exhausted iterator and a failed one look the same.
type Iterator interface {
	First()
	SeekGE(Key)
	Next()
	Valid() bool
	Key() Key
	Value() []byte
	Err() error
}
