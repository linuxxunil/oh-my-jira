package rank

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestBetween(t *testing.T) {
	keys := []string{Between("", "")}
	for range 5000 {
		at := rand.IntN(len(keys) + 1)
		if rand.IntN(3) == 0 {
			at = 0 // 一再插到最前面是最容易出錯的情況
		}
		var a, b string
		if at > 0 {
			a = keys[at-1]
		}
		if at < len(keys) {
			b = keys[at]
		}
		k := Between(a, b)
		if (a != "" && k <= a) || (b != "" && k >= b) || k[len(k)-1] == '0' {
			t.Fatalf("Between(%q,%q) = %q", a, b, k)
		}
		keys = slices.Insert(keys, at, k)
	}
}
