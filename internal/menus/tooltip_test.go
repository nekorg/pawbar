package menus

import (
	"slices"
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
		MaxWidth: wire.MaxWidth{Cells: 6},
		Pad:      wire.Pad{Top: 1, Left: 2, Right: 3},
	}
	wrapped := wrapTooltipLines(data.Lines, data.MaxWidth.Cells)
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

func TestTooltipMost(t *testing.T) {
	geo := wire.Geometry{MonW: 1440, PPCX: 16, Scale: 2, MarginX: 12}
	fit, pad := fitCells(geo), wire.Pad{Left: 1, Right: 1}
	for w, want := range map[wire.MaxWidth]int{
		{Cells: 48}:    48,
		{Px: 600}:      75,
		{Px: 1}:        1,
		{Percent: 25}:  fit / 4,
		{Percent: 100}: fit - 2,
		{Cells: 9999}:  fit - 2,
	} {
		if got := tooltipMost(geo, w, pad); got != want {
			t.Errorf("%+v: %d cells, want %d", w, got, want)
		}
	}
	if got := tooltipMost(wire.Geometry{}, wire.MaxWidth{Percent: 50}, pad); got != 0 {
		t.Errorf("unknown monitor capped at %d", got)
	}
}

func TestWrapTooltipAtSpaces(t *testing.T) {
	text := func(line []wire.TooltipSpan) (s string) {
		for _, sp := range line {
			s += sp.Text
		}
		return s
	}
	for in, want := range map[string][]string{
		"one two three":    {"one two", "three"},
		"one two  three":   {"one two", "three"},
		"abcdefghij kl":    {"abcdefgh", "ij kl"},
		"ab cdefghijklm":   {"ab", "cdefghij", "klm"},
		"  indented x":     {"  indent", "ed x"},
		"exactly8 more":    {"exactly8", "more"},
		"short":            {"short"},
		"trailing        ": {"trailing"},
	} {
		// a span border inside a word is no place to break
		half := len(in) / 2
		for _, line := range [][]wire.TooltipSpan{{{Text: in}}, {{Text: in[:half]}, {Text: in[half:], Fg: 1}}} {
			var got []string
			for _, l := range wrapTooltipLines([][]wire.TooltipSpan{line}, 8) {
				got = append(got, text(l))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%q: %q, want %q", in, got, want)
			}
		}
	}
	if got := wrapTooltipLines([][]wire.TooltipSpan{{}, {{Text: "x"}}}, 8); len(got) != 2 {
		t.Errorf("empty line lost: %v", got)
	}
}
