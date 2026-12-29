package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

func gridRowString(lay *Layout, row, n int) string {
	out := make([]byte, 0, n)
	for i := range n {
		g := lay.state[row][i].c.Grapheme
		if g == "" {
			g = " "
		}
		out = append(out, g...)
	}
	return string(out)
}

func TestMultiRowNewlineAndAlignment(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}, Layout: config.LayoutSettings{Rows: 2}}
	lay := New(nil, nil, 30, settings, config.Join{})
	lay.SetSlotCounts(1, 1, 1)

	// left: left-aligned 2-row stack
	lay.SetSnapshot(0, 0, [][]module.Segment{{module.Txt("CPU\n42%")}})
	// middle: centered 2-row stack ("14:32" centered over "Thu 10 Dec")
	lay.SetSnapshot(1, 0, [][]module.Segment{{module.Txt("14:32\nThu 10 Dec")}})
	// right: right-aligned 2-row stack
	lay.SetSnapshot(2, 0, [][]module.Segment{{module.Txt("99\n100%")}})

	lay.layout()

	r0 := gridRowString(lay, 0, 30)
	r1 := gridRowString(lay, 1, 30)
	t.Logf("row0: %q", r0)
	t.Logf("row1: %q", r1)

	if r0[:3] != "CPU" || r1[:3] != "42%" {
		t.Fatalf("left stack wrong: r0=%q r1=%q", r0[:3], r1[:3])
	}
	// middle block width is 10 ("Thu 10 Dec"), starts at (30-10)/2 = 10
	if r1[10:20] != "Thu 10 Dec" {
		t.Fatalf("middle row1 = %q, want %q", r1[10:20], "Thu 10 Dec")
	}
	// "14:32" (len 5) centered inside 10 cols => padL=2, so cols 12..17
	if r0[12:17] != "14:32" {
		t.Fatalf("middle row0[10:20] = %q, want centered 14:32", r0[10:20])
	}
	// right block width is 4 ("100%"), cols 26..30; "99" right-aligned at cols 28..30
	if r0[26:30] != "  99" || r1[26:30] != "100%" {
		t.Fatalf("right stack wrong: r0=%q r1=%q", r0[26:30], r1[26:30])
	}

	// 2D hit testing works on both rows
	if h, ok := lay.HitAtRow(12, 0, true); !ok || h.Side != 1 || h.Index != 0 {
		t.Fatalf("HitAtRow(12,0) = %+v, %v", h, ok)
	}
	if h, ok := lay.HitAtRow(10, 1, true); !ok || h.Side != 1 || h.Index != 0 {
		t.Fatalf("HitAtRow(10,1) = %+v, %v", h, ok)
	}
}

func TestVAlignTopBottomAndScale(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}, Layout: config.LayoutSettings{Rows: 2}}
	lay := New(nil, nil, 30, settings, config.Join{})
	lay.SetSlotCounts(3, 0, 0)

	topSeg := module.Txt("TOP")
	topSeg.VAlign = module.VAlignTop
	botSeg := module.Txt("BOT")
	botSeg.VAlign = module.VAlignBottom
	scaleSeg := module.Txt("AB")
	scaleSeg.VAlign = module.VAlignScale

	lay.SetSnapshot(0, 0, [][]module.Segment{{topSeg}})
	lay.SetSnapshot(0, 1, [][]module.Segment{{botSeg}})
	lay.SetSnapshot(0, 2, [][]module.Segment{{scaleSeg}})

	lay.layout()

	r0 := gridRowString(lay, 0, 12)
	r1 := gridRowString(lay, 1, 12)
	if r0[:3] != "TOP" || r1[:3] != "   " {
		t.Fatalf("VAlignTop failed: r0=%q r1=%q", r0[:3], r1[:3])
	}
	if r0[3:6] != "   " || r1[3:6] != "BOT" {
		t.Fatalf("VAlignBottom failed: r0=%q r1=%q", r0[3:6], r1[3:6])
	}
	// scaleSeg "AB" at scale 2 claims 2 cols per char (4 cols total: 6..10) and 2 rows!
	if lay.state[0][6].c.Grapheme != "A" || lay.state[0][6].c.Size.Scale() != 2 {
		t.Fatalf("scale col 6 = %+v, want A scale=2", lay.state[0][6].c)
	}
	if !lay.state[0][7].mcCont || !lay.state[1][6].mcCont || !lay.state[1][7].mcCont {
		t.Fatalf("expected mcCont on cells covered by A: (0,7)=%v (1,6)=%v (1,7)=%v",
			lay.state[0][7].mcCont, lay.state[1][6].mcCont, lay.state[1][7].mcCont)
	}
	if lay.state[0][8].c.Grapheme != "B" || lay.state[0][8].c.Size.Scale() != 2 {
		t.Fatalf("scale col 8 = %+v, want B scale=2", lay.state[0][8].c)
	}
	if h, ok := lay.HitAtRow(9, 1, true); !ok || h.Index != 2 {
		t.Fatalf("HitAtRow on multicell continuation (9,1) = %+v, %v", h, ok)
	}
}

func TestMultiRowEffectRunsMergeVertically(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}, Layout: config.LayoutSettings{Rows: 2}}
	lay := New(nil, nil, 20, settings, config.Join{})
	lay.SetSlotCounts(1, 0, 0)

	seg := module.Txt("14:32\nThu")
	seg.Effects = []module.Applied{{}}
	lay.SetSnapshot(0, 0, [][]module.Segment{{seg}})
	lay.layout()

	runs := lay.EffectRuns()
	if len(runs) != 1 {
		t.Fatalf("got %d EffectRuns, want 1 merged 2-row run: %+v", len(runs), runs)
	}
	if runs[0].C0 != 0 || runs[0].C1 != 5 || runs[0].R0 != 0 || runs[0].R1 != 2 {
		t.Fatalf("EffectRun bounds = C[%d,%d) R[%d,%d), want C[0,5) R[0,2)",
			runs[0].C0, runs[0].C1, runs[0].R0, runs[0].R1)
	}
}

func readyTestShaper(t *testing.T) *text.Shaper {
	t.Helper()
	done := make(chan struct{}, 1)
	sh := text.New(text.Options{
		FontSize: 12,
		Notify: func() {
			select {
			case done <- struct{}{}:
			default:
			}
		},
	})
	sh.SetCellSize(9, 20)
	_ = sh.Shape("a", false, false)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shaper did not become ready")
	}
	return sh
}

func TestProportionalCoalescingAndEvenRowCentering(t *testing.T) {
	sh := readyTestShaper(t)
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}, Layout: config.LayoutSettings{Rows: 2}}
	lay := New(nil, sh, 40, settings, config.Join{})
	lay.SetSlotCounts(1, 0, 0)

	font := &module.FontSpec{Proportional: true}
	s1 := module.Txt("CPU ")
	s1.Font = font
	s1.Style = vaxis.Style{Foreground: vaxis.RGBColor(200, 200, 200)}
	s2 := module.Txt("42%")
	s2.Font = font
	s2.Style = vaxis.Style{Foreground: vaxis.RGBColor(100, 220, 140), Attribute: vaxis.AttrBold}

	lay.SetSnapshot(0, 0, [][]module.Segment{{s1, s2}})
	lay.layout()

	// both adjacent rigid spans should coalesce into ONE run spanning 2 rows (valign: center on even bar)
	first := lay.state[0][0].txt
	if first == nil || first.run == nil {
		t.Fatal("expected coalesced rich run on col 0")
	}
	if first.run.Rows() != 2 {
		t.Fatalf("expected 2-row centered run, got Rows()=%d", first.run.Rows())
	}
	// every column of the coalesced run shares the same *text.Run pointer
	span := first.run.Cells()
	for col := 1; col < span; col++ {
		if lay.state[0][col].txt == nil || lay.state[0][col].txt.run != first.run {
			t.Fatalf("col %d did not share coalesced run", col)
		}
	}
	// row 1 carries hit metadata beneath the 2-row graphic
	if h, ok := lay.HitAtRow(0, 1, true); !ok || h.Side != 0 || h.Index != 0 {
		t.Fatalf("HitAtRow(0,1) = %+v, %v", h, ok)
	}
}

func TestShrunkMultiRowRunElision(t *testing.T) {
	cases := []struct {
		elide module.Elide
		want  string
	}{
		{module.ElideEnd, "abcdefghi…"},
		{module.ElideStart, "…rstuvwxyz"},
		{module.ElideMiddle, "abcde…wxyz"},
	}
	for _, c := range cases {
		settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}, Layout: config.LayoutSettings{Rows: 2}}
		lay := New(nil, nil, 10, settings, config.Join{})
		lay.SetSlotCounts(1, 0, 0)
		lay.SetSnapshot(0, 0, [][]module.Segment{{{Content: module.Text{S: "abcdefghijklmnopqrstuvwxyz", Shrink: 1, Elide: c.elide}}}})

		lay.layout()

		r0 := gridRowString(lay, 0, 10)
		r1 := gridRowString(lay, 1, 10)
		if r0 != c.want {
			t.Errorf("%v: row0 = %q, want %q", c.elide, r0, c.want)
		}
		if r1 != "          " {
			t.Errorf("%v: row1 = %q, want blank: the filler row got its own ellipsis", c.elide, r1)
		}
	}
}

// the ellipsis takes the size of the text it cuts, so it needs that much room
func TestCutScaledTextStaysOnTheBar(t *testing.T) {
	sizes := []vaxis.TextSize{vaxis.Scaled(2, 0), vaxis.Scaled(2, 3), vaxis.Scaled(3, 0), vaxis.Scaled(1, 3)}
	for _, first := range []string{"left", "middle", "right"} {
		order := []string{first}
		for _, s := range []string{"left", "middle", "right"} {
			if s != first {
				order = append(order, s)
			}
		}
		settings := config.BarSettings{
			Overflow: config.OverflowSettings{Priority: order, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}},
			Layout:   config.LayoutSettings{Rows: 3},
		}
		for _, size := range sizes {
			for width := 1; width <= 60; width++ {
				lay := New(nil, nil, width, settings, config.Join{})
				lay.SetSlotCounts(2, 1, 2)
				seg := func(s string, size vaxis.TextSize) [][]module.Segment {
					sg := module.Txt(s)
					sg.TextSize = size
					return [][]module.Segment{{sg}}
				}
				lay.SetSnapshot(0, 0, seg("abc", size))
				lay.SetSnapshot(0, 1, seg("defg", 0))
				lay.SetSnapshot(1, 0, seg("middle", size))
				lay.SetSnapshot(2, 0, seg("hijk", 0))
				lay.SetSnapshot(2, 1, seg("lmnop", size))
				lay.layout()
			}
		}
	}
}

func TestOneEllipsisOnATallBar(t *testing.T) {
	for _, side := range []int{0, 2} {
		lay := New(nil, nil, 20, config.BarSettings{
			Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}},
			Layout:   config.LayoutSettings{Rows: 2},
		}, config.Join{})
		lay.SetSlotCounts(1, 0, 1)
		lay.SetSnapshot(side, 0, [][]module.Segment{{module.Txt("abcdefghijklmnopqrstuvwxyz")}})
		lay.layout()
		r0, r1 := gridRowString(lay, 0, 20), gridRowString(lay, 1, 20)
		if strings.Count(r0+r1, "…") != 1 {
			t.Errorf("side %d: %q, %q", side, r0, r1)
		}
	}
}

func TestTrimCountsTheScaledEllipsis(t *testing.T) {
	lay := New(nil, nil, 40, config.BarSettings{
		Overflow: config.OverflowSettings{Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}},
		Layout:   config.LayoutSettings{Rows: 2},
	}, config.Join{})
	cells := lay.textToCells("abcdefgh", vaxis.Style{}, Hit{}, true, false)
	for i := range cells {
		cells[i].c.Size = vaxis.Scaled(2, 0)
	}
	for w := 1; w < totalWidth(cells); w++ {
		for name, trim := range map[string]func([]cell, int, bool) []cell{"start": lay.trimStart, "end": lay.trimEnd, "middle": lay.trimMiddle} {
			if got := totalWidth(trim(cells, w, true)); got > w {
				t.Errorf("trim %s to %d gave %d columns", name, w, got)
			}
		}
	}
}
