package batch

import (
	"slices"
	"testing"
)

func TestOrderedVisitsEveryItemOnceAndInOrder(t *testing.T) {
	for _, n := range []int{0, 1, Size - 1, Size, Size + 1, Size*Workers*2 + 7} {
		var got []int
		Ordered(n, func(from, to int) []int {
			var out []int
			for i := from; i < to; i++ {
				out = append(out, i)
			}
			return out
		}, func(part []int) { got = append(got, part...) })
		if len(got) != n || !slices.IsSorted(got) {
			t.Errorf("%d items: got %d in the wrong order", n, len(got))
		}
	}
}
