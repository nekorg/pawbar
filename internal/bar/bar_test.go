package bar

import (
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

func TestMarginPx(t *testing.T) {
	m := module.Box{
		Top:   module.Length{Value: 1},
		Right: module.Length{Value: 2},
		Left:  module.Length{Value: 6, Px: true},
	}
	if got := marginPx(m, 0, 0); got != [4]int{0, 0, 0, 6} {
		t.Fatalf("before the cell size: %v, want cell sides at 0", got)
	}
	if got := marginPx(m, 9.5, 21); got != [4]int{21, 19, 0, 6} {
		t.Fatalf("with the cell size: %v", got)
	}
}
