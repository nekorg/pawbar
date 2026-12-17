package tui

import (
	"image"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/textrun"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

func pixelLayout(sh *textrun.Shaper, width int, join config.Join, segs ...module.Segment) *Layout {
	settings := config.BarSettings{Text: config.TextSettings{Rasterize: config.RasterFull}, Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}}}
	lay := New(nil, sh, width, settings, join)
	lay.SetSlotCounts(len(segs), 0, 0)
	for i, seg := range segs {
		lay.SetSnapshot(0, i, [][]module.Segment{{seg}})
	}
	return lay
}

func pixelIcon(left, right int) module.Segment {
	return module.Segment{Content: module.Image{Img: image.NewNRGBA(image.Rect(0, 0, 10, 10)), Key: "icon", Cells: 1}, PadLeftPx: left, PadRightPx: right}
}

func TestPixelGeometry(t *testing.T) {
	sh := readyTestShaper(t)
	tip := &module.TooltipContent{Lines: [][]module.TooltipSpan{{{Text: "test"}}}}
	b := pixelIcon(1, 2)
	b.Active = true
	b.Tooltip = tip
	b.Effects = []module.Applied{{}}
	lay := pixelLayout(sh, 20, config.Join{Gap: module.Length{Value: 3, Px: true}}, pixelIcon(3, 2), b)
	lay.layout()
	if x, end, ok := lay.SpanPx(Hit{Index: 1}, 9); !ok || x != 17 || end != 29 {
		t.Fatalf("span %d..%d, want 17..29", x, end)
	}
	for x, want := range []int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -1, -1, -1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, -1} {
		h, ok, _ := lay.HitAtPixel(x, 0, 9)
		if ok != (want >= 0) || ok && h.Index != want {
			t.Errorf("x=%d: hit %+v %t want %d", x, h, ok, want)
		}
	}
	if got, x, end, ok := lay.TooltipAtPixel(17, 0, 9); !ok || got != tip || x != 17 || end != 29 {
		t.Errorf("tooltip %d..%d", x, end)
	}
	if x, end, ok := lay.ActiveSpanPx(0, 1, 9); !ok || x != 17 || end != 29 {
		t.Errorf("active %d..%d", x, end)
	}
	effects := lay.EffectRuns()
	if len(effects) != 1 || effects[0].C0*9+effects[0].InsetL != 17 || effects[0].C1*9-effects[0].InsetR != 29 {
		t.Errorf("effects %+v", effects)
	}
}

func TestExactTextPadding(t *testing.T) {
	sh := readyTestShaper(t)
	seg := module.Txt("12345")
	seg.Style.Foreground = vaxis.RGBColor(200, 200, 200)
	seg.PadLeftPx, seg.PadRightPx = 3, 2
	lay := pixelLayout(sh, 30, config.Join{}, seg)
	lay.layout()
	w := sh.ShapePixels([]textrun.StyledSpan{{Text: "12345"}}, textrun.FontStyle{}, 0, 0, 0, 1).PixelWidth()
	if x, end, ok := lay.SpanPx(Hit{}, 9); !ok || x != 0 || end != w+5 {
		t.Fatalf("got %d..%d want %d", x, end, w+5)
	}
}

func TestPixelGroupsAndSeparator(t *testing.T) {
	sh := readyTestShaper(t)
	px := func(n int) module.Length { return module.Length{Value: n, Px: true} }
	g := &config.Group{ID: 1, Padding: module.Box{Left: px(3), Right: px(4)}, Join: config.Join{
		Gap: px(2), GapHit: 1, Sep: []module.SepPiece{{Text: "|"}}, SepPad: module.Box{Left: px(1), Right: px(2)},
	}}
	lay := pixelLayout(sh, 40, config.Join{}, pixelIcon(0, 0), pixelIcon(0, 0))
	lay.SetGroups([]*config.Group{g}, [3][][]int{{{1}, {1}}})
	lay.layout()
	if x, end, ok := lay.GroupSpanPx(1, 9); !ok || x != 0 || end != 41 {
		t.Fatalf("group %d..%d, want 0..41", x, end)
	}
	spans := lay.GroupSpans(9)
	if len(spans) != 1 || spans[0].X0 != 0 || spans[0].X1 != 41 {
		t.Fatalf("shader groups %+v", spans)
	}
	for x := 0; x < 41; x++ {
		hit, ok, group := lay.HitAtPixel(x, 0, 9)
		if group != 1 || ok != (x >= 3 && x < 37) || ok && hit.Index != x/20 {
			t.Errorf("x=%d: %+v %t group %d", x, hit, ok, group)
		}
	}
}

func TestPixelAnchorsAndScale(t *testing.T) {
	sh := readyTestShaper(t)
	lay := pixelLayout(sh, 40, config.Join{})
	lay.SetSlotCounts(1, 1, 1)
	lay.SetScale(func() float64 { return 1.5 })
	for side := range 3 {
		lay.SetSnapshot(side, 0, [][]module.Segment{{pixelIcon(3, 2)}})
	}
	lay.layout()
	for side, start := range []int{0, 171, 343} {
		x, end, ok := lay.SpanPx(Hit{Side: side}, 9)
		if !ok || x != start || end != start+17 {
			t.Errorf("side %d: %d..%d, want %d..%d", side, x, end, start, start+17)
		}
	}
	lay.Resize(10)
	lay.layout()
	if start, end, _ := lay.SpanPx(Hit{Side: 2}, 9); start != 73 || end != 90 {
		t.Errorf("after resize: %d..%d", start, end)
	}
}

func TestPixelElastic(t *testing.T) {
	sh := readyTestShaper(t)
	seg := module.Segment{Content: module.Text{S: "A long elastic title with हिन्दी", Shrink: 1}, PadLeftPx: 3}
	seg.Style.Foreground = vaxis.RGBColor(255, 255, 255)
	lay := pixelLayout(sh, 10, config.Join{Gap: module.Length{Px: true, Value: 3}}, seg, pixelIcon(1, 1))
	lay.layout()
	if x, end, _ := lay.SpanPx(Hit{}, 9); x != 0 || end != 76 {
		t.Fatalf("elastic span %d..%d", x, end)
	}
	if x, end, _ := lay.SpanPx(Hit{Index: 1}, 9); x != 79 || end != 90 {
		t.Fatalf("rigid span %d..%d", x, end)
	}
	lay.Resize(100)
	lay.layout()
	if _, end, _ := lay.SpanPx(Hit{}, 9); end <= 76 {
		t.Fatalf("stale trim %d", end)
	}
}

func TestPixelOverlapHit(t *testing.T) {
	sh := readyTestShaper(t)
	lay := pixelLayout(sh, 10, config.Join{Gap: module.Length{Px: true, Value: -3}}, pixelIcon(2, 1), pixelIcon(1, 2))
	lay.layout()
	for i, want := range []int{0, 9} {
		x, end, ok := lay.SpanPx(Hit{Index: i}, 9)
		if !ok || x != want || end != want+12 {
			t.Errorf("index %d: %d..%d", i, x, end)
		}
	}
	if h, ok, _ := lay.HitAtPixel(9, 0, 9); !ok || h.Index != 1 {
		t.Fatalf("overlap: %+v", h)
	}
}

func TestPixelOverlapTrim(t *testing.T) {
	sh := readyTestShaper(t)
	lay := pixelLayout(sh, 2, config.Join{Gap: module.Length{Value: -12, Px: true}})
	lay.SetSlotCounts(0, 0, 2)
	lay.SetSnapshot(2, 0, [][]module.Segment{{pixelIcon(6, 6)}})
	lay.SetSnapshot(2, 1, [][]module.Segment{{pixelIcon(0, 0)}})
	lay.layout()

	// the 12px overlap can recover only the 9px spent on the last icon.
	for i, want := range [][2]int{{0, 18}, {6, 15}} {
		x, end, ok := lay.SpanPx(Hit{Side: 2, Index: i}, 9)
		if !ok || x != want[0] || end != want[1] {
			t.Fatalf("slot %d: %d..%d, want %d..%d", i, x, end, want[0], want[1])
		}
	}
	for x := range lay.extent() {
		want := 0
		if x >= 6 && x < 15 {
			want = 1
		}
		h, ok, _ := lay.HitAtPixel(x, 0, 9)
		if !ok || h.Side != 2 || h.Index != want {
			t.Errorf("x=%d: hit %+v, ok=%t, want right slot %d", x, h, ok, want)
		}
	}
}

func TestPixelOverlapTrimBudget(t *testing.T) {
	blank := func(w int) cell { return pixelBlank(w, vaxis.Style{}, Hit{}, false, true) }
	lay := Layout{px: 9, ellipsisWidth: 9, ellipsisCells: []cell{blank(9)}}
	line := []cell{blank(9), blank(-12), blank(30), blank(-12), blank(9)}
	for _, right := range []bool{false, true} {
		for _, ellipsis := range []bool{false, true} {
			for width := 1; width < 30; width++ {
				trimmed := lay.trimPixels(line, width, ellipsis, right)
				if used := occupiedWidth(trimmed); used > width {
					t.Fatalf("right=%t ellipsis=%t: occupied %dpx, budget %dpx", right, ellipsis, used, width)
				}
			}
		}
	}
}

func TestPixelVerticalAlignment(t *testing.T) {
	sh := readyTestShaper(t)
	px := func(v int) module.Length { return module.Length{Value: v, Px: true} }
	seg := padded(module.Txt("X"), px(2), px(4))
	seg.Style.Foreground = red
	lay := pixelLayout(sh, 30, config.Join{}, seg)
	lay.rows = 3
	lay.Resize(30)
	g := &config.Group{ID: 1, Padding: module.Box{Top: px(3), Bottom: px(1)}}
	lay.SetGroups([]*config.Group{g}, [3][][]int{{{1}}})
	for _, tc := range []struct {
		align module.VAlign
		y     int
	}{{module.VAlignTop, 5}, {module.VAlignCenter, 20}, {module.VAlignBottom, 35}} {
		seg.VAlign = tc.align
		lay.SetSnapshot(0, 0, [][]module.Segment{{seg}})
		lay.layout()
		rows := 1
		if tc.y%20 != 0 {
			rows = 2
		}
		expected := sh.ShapePixels([]textrun.StyledSpan{lay.styledSpan("X", seg.Style)}, textrun.FontStyle{}, 0, 0, tc.y%20, rows)
		for row, line := range lay.state {
			if len(line) != 1 || (line[0].txt != nil) != (row == tc.y/20) || (line[0].txt != nil && line[0].txt.run != expected) {
				t.Errorf("valign %d: row %d, want y=%d", tc.align, row, tc.y)
			}
		}
	}
}

func TestPixelReloadUnits(t *testing.T) {
	sh := readyTestShaper(t)
	seg := pixelIcon(2, 3)
	lay := pixelLayout(sh, 30, config.Join{}, seg)
	for _, mode := range []config.RasterMode{config.RasterFull, config.RasterOff, config.RasterComplex, config.RasterLayout, config.RasterFull} {
		lay.Configure(30, config.BarSettings{Text: config.TextSettings{Rasterize: mode}, Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}}, config.Join{})
		lay.layout()
		unit := 1
		if mode == config.RasterFull || mode == config.RasterLayout {
			unit = 9
		}
		if lay.extent() != 30*unit || lay.ellipsisWidth != unit {
			t.Errorf("%s extent %d ellipsis %d", mode, lay.extent(), lay.ellipsisWidth)
		}
	}
	lay.SetSnapshot(0, 0, [][]module.Segment{{pixelIcon(0, 0)}})
	lay.layout()
	if lay.px != 0 || len(lay.occ) != 30 {
		t.Fatal("old pixel geometry after last px length disappeared")
	}
}

func TestPixelCellPaddingAndJoins(t *testing.T) {
	sh := readyTestShaper(t)
	pad := module.Txt("  ")
	pad.CellPadding = true
	pad.Font = &module.FontSpec{Size: 35, Proportional: true}
	lay := pixelLayout(sh, 30, config.Join{Gap: module.Length{Value: 1}}, pad, pixelIcon(2, 2))
	lay.layout()
	if x, end, ok := lay.SpanPx(Hit{Index: 1}, 9); !ok || x != 27 || end != 40 {
		t.Fatalf("bare widths changed with font: %d..%d", x, end)
	}
}

func TestPixelMultilinePadding(t *testing.T) {
	sh := readyTestShaper(t)
	seg := module.Txt("ABCD\nX")
	seg.PadLeftPx, seg.PadRightPx = 2, 3
	seg.Style.Foreground = red
	lay := pixelLayout(sh, 40, config.Join{}, seg)
	lay.rows = 2
	lay.Resize(40)
	lay.layout()
	advance := sh.ShapePixels([]textrun.StyledSpan{lay.styledSpan("ABCD", seg.Style)}, textrun.FontStyle{}, 0, 0, 0, 1).PixelWidth()
	for row, line := range lay.state {
		if w := occupiedWidth(line); w != advance+5 {
			t.Fatalf("row %d got %d, want %d", row, w, advance+5)
		}
		if h, ok, _ := lay.HitAtPixel(advance+4, row, 9); !ok || h.Index != 0 {
			t.Fatalf("row %d missing trailing pad", row)
		}
	}
}

func TestPixelMixedPlacement(t *testing.T) {
	sh := readyTestShaper(t)
	plain := module.Txt("AB")
	plain.Style.Foreground = red
	sized := plain
	sized.TextSize = vaxis.Scaled(2, 0)
	lay := pixelLayout(sh, 40, config.Join{}, plain, plain, sized)
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}}}
	lay.Configure(40, settings, config.Join{Gap: module.Length{Value: 3, Px: true}})
	lay.layout()
	line := lay.state[0]
	if lay.px != 9 || len(line) != 8 || line[0].x != 0 || line[0].txt != nil || line[3].x != 21 || line[6].x != 42 || line[6].c.Size != sized.TextSize || line[6].txt != nil {
		t.Fatalf("default mixed layout: %+v", line)
	}
	shifted, count := lay.shiftedText(line[3:5])
	if count != 2 || shifted.advance != 18 || shifted.x != 21 || shifted.txt == nil {
		t.Fatalf("off-grid glyphs: %+v (%d)", shifted, count)
	}
	for x := 0; x < 78; x++ {
		want := -1
		switch {
		case x < 18:
			want = 0
		case x >= 21 && x < 39:
			want = 1
		case x >= 42:
			want = 2
		}
		hit, ok, _ := lay.HitAtPixel(x, 0, 9)
		if ok != (want >= 0) || ok && hit.Index != want {
			t.Errorf("x %d: %v %v", x, hit, ok)
		}
	}
}

func TestPixelGapClaimAndTooltip(t *testing.T) {
	sh := readyTestShaper(t)
	a, b := pixelIcon(0, 0), pixelIcon(0, 0)
	a.Tooltip = &module.TooltipContent{Lines: [][]module.TooltipSpan{{{Text: "A"}}}}
	b.Tooltip = &module.TooltipContent{Lines: [][]module.TooltipSpan{{{Text: "B"}}}}
	lay := pixelLayout(sh, 40, config.Join{Gap: module.Length{Value: 8, Px: true}, GapHit: .5}, a, b)
	lay.layout()
	for i, want := range []int{0, 0, -1, -1, -1, -1, 1, 1} {
		x := 9 + i
		hit, ok, _ := lay.HitAtPixel(x, 0, 9)
		tip, start, end, tipOK := lay.TooltipAtPixel(x, 0, 9)
		if ok != (want >= 0) || ok != tipOK || ok && (hit.Index != want || start != 17*want || end != start+9 || tip != []*module.TooltipContent{a.Tooltip, b.Tooltip}[want]) {
			t.Errorf("x=%d: %v %v tooltip %v %d..%d", x, hit, ok, tipOK, start, end)
		}
	}
}

func TestTightPixelPadding(t *testing.T) {
	sh := readyTestShaper(t)
	px := func(v int) module.Length { return module.Length{Value: v, Px: true} }
	seg := module.Txt("Agy")
	seg.Style.Foreground = red
	lay := pixelLayout(sh, 40, config.Join{}, seg)
	span := lay.styledSpan("Agy", seg.Style)
	natural := sh.ShapePixels([]textrun.StyledSpan{span}, textrun.FontStyle{}, 0, 0, 0, 1)
	for _, tc := range []struct {
		top, bottom, y int
		align          module.VAlign
	}{
		{6, 6, 0, module.VAlignCenter},
		{6, 0, 3, module.VAlignCenter},
		{0, 6, -3, module.VAlignCenter},
		{5, 2, 5, module.VAlignTop},
		{1, 7, -7, module.VAlignBottom},
	} {
		seg.VAlign = tc.align
		lay.SetSnapshot(0, 0, [][]module.Segment{{padded(seg, px(tc.top), px(tc.bottom))}})
		lay.layout()
		want := sh.ShapePixels([]textrun.StyledSpan{span}, textrun.FontStyle{}, 0, 0, tc.y, 1)
		c := lay.state[0][0]
		if c.txt == nil || c.txt.run != want || c.advance != natural.PixelWidth() {
			t.Errorf("%+v: got %+v", tc, c)
		}
	}
	lay.SetSnapshot(0, 0, [][]module.Segment{{padded(seg, px(10), px(10))}})
	lay.layout()
	if c := lay.state[0][0]; c.txt != nil || c.advance != natural.PixelWidth() {
		t.Fatalf("zero inner height: %+v", c)
	}
}

func TestPixelItemInsetsAreIndependent(t *testing.T) {
	sh := readyTestShaper(t)
	seg := module.Txt("A")
	seg.Style.Foreground = red
	pad := module.Length{Value: 6, Px: true}
	lay := pixelLayout(sh, 40, config.Join{}, seg)
	lay.SetSnapshot(0, 0, [][]module.Segment{{padded(seg, pad, module.Length{}), padded(seg, module.Length{}, pad)}})
	lay.layout()
	if len(lay.state[0]) != 2 {
		t.Fatal("items with different baselines were merged")
	}
	for i, y := range []int{3, -3} {
		want := sh.ShapePixels([]textrun.StyledSpan{lay.styledSpan("A", seg.Style)}, textrun.FontStyle{}, 0, 0, y, 1)
		if c := lay.state[0][i]; c.txt == nil || c.txt.run != want {
			t.Errorf("item %d, want y=%d", i, y)
		}
	}
}

func TestIncrementalTextPlacements(t *testing.T) {
	sh := readyTestShaper(t)
	win := vaxis.NewOffscreenWindowPixels(80, 1, 9, 20)
	lay := pixelLayout(sh, 80, config.Join{}, module.Txt(""))
	render := func(text string) []vaxis.PlacementSnapshot {
		seg := module.Txt(text)
		seg.Style.Foreground = vaxis.RGBColor(200, 200, 200)
		seg.PadLeftPx = 3
		lay.SetSnapshot(0, 0, [][]module.Segment{{seg}})
		win.Vx.BeginGraphicsFrame()
		lay.Render(win)
		return win.Vx.Snapshot().Placements()
	}
	baseline := render("a long changing title x")
	a := render("a long changing title y")
	b := render("a long changing title z")
	if len(baseline) != 1 || len(a) != 2 || len(b) != 2 || a[0] != b[0] || a[0].ImageID != baseline[0].ImageID || a[0].SourceWidth <= 0 || a[1].ImageID == b[1].ImageID || a[0].XOffset != baseline[0].XOffset {
		t.Fatalf("placements: %v -> %v -> %v", baseline, a, b)
	}
	if got := render("short"); len(got) != 1 {
		t.Fatalf("stale placements: %v", got)
	}
}
