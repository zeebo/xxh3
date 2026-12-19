//go:build arm64 && !purego && !tinygo

package xxh3

import (
	"math/rand"
	"testing"
	"unsafe"
)

// TestAccumBlocksNEON checks the NEON accumulators against the scalar ones: withGeneric doesn't
// turn NEON off, and the C vectors stop at about 2 blocks.
func TestAccumBlocksNEON(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	data := make([]byte, 64<<10+_block)
	rng.Read(data)
	var seeded [secretSize]byte
	rng.Read(seeded[:])
	start := [8]u64{prime32_3, prime64_1, prime64_2, prime64_3, prime64_4, prime32_2, prime64_5, prime32_1}
	keys := []struct {
		name string
		k    ptr
	}{
		{"default", key},
		{"seeded", ptr(&seeded)},
	}
	for _, k := range keys {
		for _, blocks := range []u64{1, 2, 3, 16, 64} {
			for _, off := range []int{0, 1, 7, 8, 63} {
				got, want := start, start
				p := ptr(&data[off])
				accumBlocksNEON(&got, p, k.k, blocks)
				for i := range blocks {
					accumBlockScalar(&want, unsafe.Add(p, i*_block), k.k)
				}
				if got != want {
					t.Fatalf("%s: %d blocks at offset %d: %x != %x", k.name, blocks, off, got, want)
				}
			}
		}
		for _, l := range []u64{241, 1023, 1024, 1025, 1088, 2047, 2048, 2049, 4932, 10233, 32 << 10, 32<<10 + 1, 64 << 10} {
			got, want := start, start
			accumNEON(&got, ptr(&data[0]), k.k, l)
			accumScalar(&want, ptr(&data[0]), k.k, l)
			if got != want {
				t.Fatalf("%s: length %d: %x != %x", k.name, l, got, want)
			}
		}
		// Every count of stripes in the last block, after 0, 1 and 2 whole blocks.
		for l := u64(_stripe); l <= 3*_block+_stripe; l++ {
			got, want := start, start
			accumNEON(&got, ptr(&data[1]), k.k, l)
			accumScalar(&want, ptr(&data[1]), k.k, l)
			if got != want {
				t.Fatalf("%s: length %d: %x != %x", k.name, l, got, want)
			}
		}
	}
}

// TestHasherNEONSplits checks Hasher writes of random sizes, which mix the buffered single-block
// and in-place multi-block paths, against Hash.
func TestHasherNEONSplits(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	data := make([]byte, 300<<10)
	rng.Read(data)
	for range 200 {
		n := rng.Intn(len(data))
		h := New()
		for b := data[:n]; len(b) > 0; {
			w := min(len(b), rng.Intn(20<<10)+1)
			h.Write(b[:w])
			b = b[w:]
		}
		if got, want := h.Sum64(), Hash(data[:n]); got != want {
			t.Fatalf("length %d: %x != %x", n, got, want)
		}
	}
}
