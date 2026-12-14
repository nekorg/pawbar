package cmd

import (
	"testing"

	"go.rockorager.dev/vaxis"
)

// numbers from a 26px bar at scale 2: kitty sent the top-pixel press as y=-7
func TestIntoPadBand(t *testing.T) {
	sz := vaxis.Resize{Cols: 180, Rows: 1, XPixel: 2880, YPixel: 40}
	tests := []struct {
		name    string
		pad, x  int
		y       int
		ok      bool
		row, yo int
	}{
		{"top edge", 7, 90, -7, true, 0, 0},
		{"top slack", 7, 90, -8, true, 0, 0},
		{"above the bar", 7, 90, -9, false, 0, 0},
		{"bottom band", 7, 90, 46, true, 0, 39},
		{"below the bar", 7, 90, 48, false, 0, 0},
		{"off to the side", 7, 2880, -3, false, 0, 0},
		{"no padding", 0, 90, -1, false, 0, 0},
	}
	for _, tc := range tests {
		row, y := -1, tc.y
		ok := intoPadBand(sz, tc.pad, tc.x, &row, &y)
		if ok != tc.ok {
			t.Errorf("%s: ok = %v, want %v", tc.name, ok, tc.ok)
			continue
		}
		if ok && (row != tc.row || y != tc.yo) {
			t.Errorf("%s: row %d y %d, want row %d y %d", tc.name, row, y, tc.row, tc.yo)
		}
	}
}
