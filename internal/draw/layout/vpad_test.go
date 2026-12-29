package layout

import (
	"image"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
)

func vpadLayout(rows int, segs ...module.Segment) *Layout {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}}, Layout: config.LayoutSettings{Rows: rows}}
	lay := New(nil, nil, 20, settings, config.Join{})
	lay.SetSlotCounts(1, 0, 0)
	lay.SetSnapshot(0, 0, [][]module.Segment{segs})
	lay.layout()
	return lay
}

func padded(seg module.Segment, top, bottom module.Length) module.Segment {
	seg.PadTop, seg.PadBottom = top, bottom
	return seg
}

func textRowOf(t *testing.T, lay *Layout, text string, rows int) int {
	t.Helper()
	at := -1
	for r := range rows {
		if strings.HasPrefix(gridRowString(lay, r, 20), text) {
			if at >= 0 {
				t.Fatalf("%q on rows %d and %d", text, at, r)
			}
			at = r
		}
	}
	return at
}

func TestVerticalPaddingMovesTextByRows(t *testing.T) {
	cell := func(n int) module.Length { return module.Length{Value: n} }
	px := func(n int) module.Length { return module.Length{Value: n, Px: true} }
	top := func(s module.Segment) module.Segment { s.VAlign = module.VAlignTop; return s }
	bottom := func(s module.Segment) module.Segment { s.VAlign = module.VAlignBottom; return s }
	for _, c := range []struct {
		name string
		rows int
		seg  module.Segment
		want int
	}{
		{"top 1", 3, padded(top(module.Txt("A")), cell(1), cell(0)), 1},
		{"px rounds up to a row", 3, padded(top(module.Txt("A")), px(2), cell(0)), 1},
		{"bottom 1", 3, padded(bottom(module.Txt("A")), cell(0), cell(1)), 1},
		{"center in what is left", 4, padded(module.Txt("A"), cell(1), cell(0)), 2},
		{"no room left", 2, padded(module.Txt("A"), cell(1), cell(1)), -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			lay := vpadLayout(c.rows, c.seg)
			if got := textRowOf(t, lay, "A", c.rows); got != c.want {
				t.Fatalf("A on row %d, want %d", got, c.want)
			}
		})
	}
}

func TestVerticalPaddingShiftsLines(t *testing.T) {
	lay := vpadLayout(3, padded(module.Txt("A\nB"), module.Length{Value: 1}, module.Length{}))
	if a, b := textRowOf(t, lay, "A", 3), textRowOf(t, lay, "B", 3); a != 1 || b != 2 {
		t.Fatalf("A on %d, B on %d, want 1 and 2", a, b)
	}
	lay = vpadLayout(3, padded(module.Txt("A\nB\nC"), module.Length{Value: 1}, module.Length{}))
	if c := textRowOf(t, lay, "C", 3); c != -1 {
		t.Fatalf("C on row %d, want dropped past the padding", c)
	}
}

func TestVerticalPaddingInsetsImages(t *testing.T) {
	img := module.Segment{Content: module.Image{Img: image.NewRGBA(image.Rect(0, 0, 4, 4)), Cells: 1}}
	img = padded(img, module.Length{Value: 3, Px: true}, module.Length{Value: 1})
	for _, rows := range []int{1, 3} {
		lay := vpadLayout(rows, img)
		ic := lay.state[0][0].img
		if ic == nil {
			t.Fatalf("rows %d: no image head on row 0", rows)
		}
		if ic.padT != 3 || ic.padB != lay.cellHPx() || ic.rows != rows {
			t.Fatalf("rows %d: padT %d padB %d rows %d, want 3, %d, %d", rows, ic.padT, ic.padB, ic.rows, lay.cellHPx(), rows)
		}
	}
}

func TestIconBoxMatchesPaddedHeight(t *testing.T) {
	pad := module.Box{Top: module.Length{Value: 2, Px: true}, Bottom: module.Length{Value: 2, Px: true}}
	for _, tc := range []struct {
		rows, want int
		pads       []module.Box
	}{
		{1, 20, nil}, {1, 16, []module.Box{pad}}, {1, 12, []module.Box{pad, pad}},
		{2, 20, []module.Box{pad}}, {1, 0, []module.Box{{Top: module.Length{Value: 1}}}},
	} {
		if got := IconBox(2, tc.rows, 16, 30, 1.5, tc.pads...); got != tc.want {
			t.Errorf("%+v: got %d", tc, got)
		}
	}
}

func TestNestedVerticalPadding(t *testing.T) {
	lay := vpadLayout(4)
	lay.SetSlotCounts(2, 0, 0)
	one := module.Length{Value: 1}
	outer := &config.Group{ID: 1, Padding: module.Box{Top: one}}
	inner := &config.Group{ID: 2, Padding: module.Box{Top: one}, Join: testGap("|")}
	inner.Join.SepPad.Top = one
	lay.SetGroups([]*config.Group{outer, inner}, [3][][]int{{{1, 2}, {1, 2}}})
	a := module.Txt("a")
	a.VAlign = module.VAlignTop
	lay.SetSnapshot(0, 0, [][]module.Segment{{a}})
	img := module.Segment{Content: module.Image{Img: image.NewRGBA(image.Rect(0, 0, 4, 4)), Cells: 1}}
	lay.SetSnapshot(0, 1, [][]module.Segment{{img}})
	lay.layout()
	if row := textRowOf(t, lay, "a", 4); row != 2 {
		t.Errorf("text on row %d", row)
	}
	if got := gridRowString(lay, 3, 20); !strings.HasPrefix(got, " |") {
		t.Errorf("separator missing: %q", got)
	}
	if head := lay.state[0][2].img; head == nil || head.padT != 2*lay.cellHPx() {
		t.Errorf("image padding: %+v", head)
	}
}

func TestScaledIconPadding(t *testing.T) {
	lay := vpadLayout(1)
	lay.SetScale(func() float64 { return 1.5 })
	px := module.Length{Value: 2, Px: true}
	seg := padded(module.Segment{Content: module.Image{Img: image.NewRGBA(image.Rect(0, 0, 16, 16)), Cells: 2}}, px, px)
	lay.SetSnapshot(0, 0, [][]module.Segment{{seg}})
	lay.layout()
	ic := lay.state[0][0].img
	if ic == nil || ic.padT != 3 || ic.padB != 3 {
		t.Fatalf("2px at 1.5x: %+v", ic)
	}
}
