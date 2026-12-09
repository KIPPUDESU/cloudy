package player

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// A missing, repeated or out-of-range track invalidates the entire saved or shared order.
func TestRustFullOrder(t *testing.T) {
	useTestRustQueue(t)
	rng := rand.New(rand.NewPCG(37, 5))
	for _, n := range []int{0, 1, 63, 64, 65, 8191, 8192, 8193, 16384} {
		order := rng.Perm(n)
		check := func(order []int, want bool) {
			t.Helper()
			valid, handled := nativeFullOrder(order)
			if !handled || valid != want || fullOrder(order, n) != want {
				t.Fatalf("order of %d: native (%v, %v), want %v", n, valid, handled, want)
			}
		}
		check(order, true)
		if n == 0 {
			continue
		}
		broken := slices.Clone(order)
		for _, index := range []int{-1, n, n + 63} {
			broken[n-1] = index
			check(broken, false)
		}
		if n > 1 {
			broken[n-1] = broken[0]
			check(broken, false)
		}
	}
}

// A missing optional symbol or failed native validator falls back to checking the complete order in Go.
func TestFullOrderFallback(t *testing.T) {
	previous := nativeQueue.Swap(nil)
	t.Cleanup(func() { nativeQueue.Store(previous) })
	order := rand.New(rand.NewPCG(12, 34)).Perm(16384)
	broken := slices.Clone(order)
	broken[len(broken)-1] = broken[0]
	for _, lib := range []*queueLibrary{nil, {}, {validOrder: func(*int, uintptr) uint8 { return 2 }}} {
		nativeQueue.Store(lib)
		if !fullOrder(order, len(order)) || fullOrder(broken, len(broken)) {
			t.Fatal("fallback did not distinguish a permutation from a duplicate")
		}
	}
}

func BenchmarkFullOrder(b *testing.B) {
	useTestRustQueue(b)
	for _, n := range []int{64, 512, 2048, 8192, 65536} {
		order := rand.New(rand.NewPCG(36, 6)).Perm(n)
		b.Run(fmt.Sprintf("%d/Go", n), func(b *testing.B) {
			for b.Loop() {
				if !fullOrderGo(order) {
					b.Fatal("rejected valid order")
				}
			}
		})
		b.Run(fmt.Sprintf("%d/Rust", n), func(b *testing.B) {
			for b.Loop() {
				if valid, handled := nativeFullOrder(order); !handled || !valid {
					b.Fatal("rejected valid order")
				}
			}
		})
	}
}
