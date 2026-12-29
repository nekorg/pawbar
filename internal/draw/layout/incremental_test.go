package layout

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

// copies cells without the shape cache's used flag, which sweeps clear in map order
func withoutCacheMarks(rows [][]cell) [][]cell {
	out := make([][]cell, len(rows))
	for i, row := range rows {
		out[i] = slices.Clone(row)
		for j := range out[i] {
			txt := out[i][j].txt
			if txt == nil || txt.run == nil {
				continue
			}
			t, run := *txt, *txt.run
			clearUsed(&run)
			t.run = &run
			out[i][j].txt = &t
		}
	}
	return out
}

func clearUsed(r *text.Run) {
	*(*bool)(reflect.ValueOf(r).Elem().FieldByName("used").Addr().UnsafePointer()) = false
}

func TestRetainedGeometryMatchesFresh(t *testing.T) {
	sh := readyTestShaper(t)
	newBar := func() *Layout {
		l := pixelLayout(sh, 96, config.Join{Gap: module.Length{Px: true, Value: 3}}, module.Txt("A"), module.Txt("B"))
		l.SetSlotCounts(2, 1, 1)
		return l
	}
	a, b := newBar(), newBar()
	snapshot := func(l *Layout, s, i int, str string) {
		t := module.Txt(str)
		t.Style.Foreground = vaxis.RGBColor(200, 200, 200)
		t.PadLeftPx = 2
		l.SetSnapshot(s, i, [][]module.Segment{{t}})
	}
	for _, l := range []*Layout{a, b} {
		snapshot(l, 0, 0, "term")
		snapshot(l, 1, 0, "12:45")
		snapshot(l, 2, 0, "BAT 72%")
	}
	reused := false
	for n := range 128 {
		name := fmt.Sprintf("Neovim +%03d", n)
		if n%15 == 0 {
			name = "हिन्दी العربية | 東京"
		}
		if n%23 == 1 {
			name = ""
		}
		if n%32 == 0 {
			name = fmt.Sprintf("%090d", n)
		}
		for _, l := range []*Layout{a, b} {
			snapshot(l, 0, 1, name)
			if n == 64 {
				l.Resize(63)
			}
		}
		b.Invalidate()
		if a.reposition() {
			reused = true
		} else {
			a.layout()
		}
		b.layout()
		if !reflect.DeepEqual(withoutCacheMarks(a.state), withoutCacheMarks(b.state)) {
			t.Fatalf("frame %d layout differs", n)
		}
		for x := 0; x < a.extent(); x += 3 {
			a1, a2, a3 := a.HitAtPixel(x, 0, 9)
			b1, b2, b3 := b.HitAtPixel(x, 0, 9)
			if a1 != b1 || a2 != b2 || a3 != b3 {
				t.Fatalf("frame %d hit at %d", n, x)
			}
		}
	}
	if !reused {
		t.Fatal("no reuse")
	}
}
