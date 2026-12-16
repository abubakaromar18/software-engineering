package bloom

import (
	"fmt"
	"math"
	"testing"
)

func TestNoFalseNegativesAndExpectedRate(t *testing.T) {
	for _, n := range []int{1, 10, 1000, 20000} {
		for _, bits := range []int{1, 5, 10, 16} {
			var hashes []uint64
			for i := range n {
				hashes = append(hashes, Hash(fmt.Appendf(nil, "in-%d", i)))
			}
			f := Build(hashes, bits)
			for i, h := range hashes {
				if !f.MayContain(h) {
					t.Fatalf("n=%d bits=%d: key %d is missing", n, bits, i)
				}
			}
			const probes = 20000
			hits := 0
			for i := range probes {
				if f.MayContain(Hash(fmt.Appendf(nil, "out-%d", i))) {
					hits++
				}
			}
			rate, want := float64(hits)/probes, math.Pow(0.6185, float64(bits))
			if rate > want*1.25+0.002 {
				t.Errorf("n=%d bits=%d: false positive rate %.4f, theory says %.4f", n, bits, rate, want)
			}
		}
	}
}

func TestEmptyFilterMatchesEverything(t *testing.T) {
	if !Filter(nil).MayContain(Hash([]byte("x"))) {
		t.Error("a missing filter must not exclude keys")
	}
}

// The hash is part of the file format: changing it would hide existing keys.
func TestHashIsStable(t *testing.T) {
	if got := Hash([]byte("lsm")); got != 0x41a841a97fe85354 {
		t.Errorf("Hash(lsm) = %#x", got)
	}
}
