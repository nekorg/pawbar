package menus

import (
	"testing"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

func TestWrapTooltipLinesAndDims(t *testing.T) {
	data := wire.TooltipData{
		Lines: [][]wire.TooltipSpan{
			{{Text: "Title", Attr: 1}},
			{{Text: "abcdefghij", Fg: 0x123456}},
		},
		MaxWidth: 6,
		Pad:      wire.Pad{Top: 1, Left: 2, Right: 3},
	}
	wrapped := wrapTooltipLines(data.Lines, data.MaxWidth)
	if len(wrapped) != 3 {
		t.Fatalf("expected 3 wrapped lines, got %d: %#v", len(wrapped), wrapped)
	}
	if wrapped[1][0].Text != "abcdef" || wrapped[2][0].Text != "ghij" || wrapped[2][0].Fg != 0x123456 {
		t.Errorf("unexpected wrap result: %#v", wrapped)
	}
	w, h := tooltipDims(data)
	if w != 6+5 || h != 3+1 {
		t.Errorf("dims = (%d, %d), want (11, 4)", w, h)
	}
}

func TestClampAtCenteredTooltipAndGap(t *testing.T) {
	geo := wire.Geometry{
		MonW:    1280,
		MonH:    720,
		PPCX:    10,
		PPCY:    20,
		Scale:   1,
		MarginX: 12,
		Align:   menu.AlignCenter,
		Gap:     4,
	}
	// 20 cells = 200px wide; centered at x=640 -> left edge 540; y=36 + gap 4 = 40
	x, y := clampAt(640, 36, 20, 3, geo)
	if x != 540 || y != 40 {
		t.Fatalf("top centered = (%d, %d), want (540, 40)", x, y)
	}

	// off both sides by the margin, and still 4 from the bar
	for at, want := range map[int]int{30: 12, 1270: 1280 - 200 - 12 - kittyExtra} {
		if x, y = clampAt(at, 36, 20, 3, geo); x != want || y != 40 {
			t.Fatalf("clamped at %d = (%d, %d), want (%d, 40)", at, x, y, want)
		}
	}

	// bottom bar opens upward with gap above bar
	geo.OpenUp = true
	x, y = clampAt(640, 684, 20, 3, geo)
	// hLog = 60, y = 684 - (60 + 4) = 620
	if x != 540 || y != 620 {
		t.Fatalf("bottom centered = (%d, %d), want (540, 620)", x, y)
	}
}
