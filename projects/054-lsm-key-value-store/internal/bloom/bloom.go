// Package bloom implements the Bloom filter stored in each table. It lets a
// point lookup skip a table that cannot hold the key, without reading a block.
package bloom

import (
	"math"
	"math/bits"
)

const maxProbes = 30

// Hash returns the filter hash of a key: FNV-1a with a finalizer to spread
// entropy into the high bits. It is part of the file format.
func Hash(key []byte) uint64 {
	h := uint64(14695981039346656037)
	for _, b := range key {
		h = (h ^ uint64(b)) * 1099511628211
	}
	h = (h ^ h>>33) * 0xff51afd7ed558ccd
	h = (h ^ h>>33) * 0xc4ceb9fe1a85ec53
	return h ^ h>>33
}

// Filter is an encoded filter: a bit array followed by one probe-count byte.
type Filter []byte

// Build returns a filter for the given key hashes. The false-positive rate is
// about 0.6185^bitsPerKey: 1% at 10 bits.
func Build(hashes []uint64, bitsPerKey int) Filter {
	probes := min(max(int(math.Round(float64(bitsPerKey)*math.Ln2)), 1), maxProbes)
	words := (max(len(hashes)*bitsPerKey, 64) + 63) / 64
	f := make(Filter, words*8+1)
	f[len(f)-1] = byte(probes)
	size := uint64(words * 64)
	for _, h := range hashes {
		step := stepOf(h)
		for range probes {
			bit := h % size
			f[bit/8] |= 1 << (bit % 8)
			h += step
		}
	}
	return f
}

// MayContain reports whether the key with this hash may be in the set. False is
// always right. An empty filter matches everything.
func (f Filter) MayContain(h uint64) bool {
	if len(f) < 2 {
		return true
	}
	size, step := uint64(len(f)-1)*8, stepOf(h)
	for range f[len(f)-1] {
		bit := h % size
		if f[bit/8]&(1<<(bit%8)) == 0 {
			return false
		}
		h += step
	}
	return true
}

// stepOf derives the second hash for double hashing (Kirsch-Mitzenmacher): the
// same hash with its halves swapped, forced odd so that it is never zero.
func stepOf(h uint64) uint64 { return bits.RotateLeft64(h, 32) | 1 }
