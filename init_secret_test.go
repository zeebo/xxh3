package xxh3

import (
	"math/rand"
	"testing"
)

// TestInitSecret checks the secret derivation in use against the scalar one.
func TestInitSecret(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	seeds := []u64{0, 1, 1 << 32, 1 << 63, ^u64(0), rng.Uint64(), rng.Uint64(), rng.Uint64()}
	for _, seed := range seeds {
		// Guard bytes on both sides catch writes outside the secret.
		var got, want [secretSize + 32]byte
		rng.Read(got[:])
		copy(want[:], got[:])
		initSecret(ptr(&got[16]), seed)
		initSecretScalar(ptr(&want[16]), seed)
		if got != want {
			t.Errorf("seed %#x: got %x, want %x", seed, got, want)
		}
	}
}

func BenchmarkInitSecret(b *testing.B) {
	var secret [secretSize]byte
	for i := range b.N {
		initSecret(ptr(&secret), u64(i)|1)
	}
}

func BenchmarkInitSecretScalar(b *testing.B) {
	var secret [secretSize]byte
	for i := range b.N {
		initSecretScalar(ptr(&secret), u64(i)|1)
	}
}
