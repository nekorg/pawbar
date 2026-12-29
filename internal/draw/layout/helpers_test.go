// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"slices"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
)

// setup lays out one side (left) from a slot description: each slot is its
// rendered text ("" for a module that rendered nothing) and whether it is a
// join entry, whose text is then its gap or separator.
func setup(t *testing.T, gap string, slots []slot) *Layout {
	t.Helper()
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}}
	lay := New(nil, nil, 200, settings, testGap(gap))
	lay.SetSlotCounts(len(slots), 0, 0)

	joins := make([]*config.Join, len(slots))
	for i, s := range slots {
		if s.spacer {
			j := testGap(s.text)
			joins[i] = &j
		}
	}
	lay.SetJoinSlots(joins, nil, nil)

	for i, s := range slots {
		if s.text == "" {
			lay.SetSnapshot(0, i, [][]module.Segment{nil})
			continue
		}
		lay.SetSnapshot(0, i, [][]module.Segment{{{Content: module.Text{S: s.text}}}})
	}
	return lay
}

type slot struct {
	text   string
	spacer bool
}

func cellsText(cells []cell) string {
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(c.c.Grapheme)
	}
	return b.String()
}

// testGap is an unstyled join: blanks are a gap, anything else a separator
func testGap(s string) config.Join {
	if strings.TrimSpace(s) == "" {
		return config.Join{Gap: module.Length{Value: len(s)}, GapHit: 1}
	}
	return config.Join{Sep: []config.SepPiece{{Text: s}}, GapHit: 1}
}

func runsText(runs []run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(cellsText(r.cells))
	}
	return b.String()
}

func runsCells(runs []run) []cell {
	var out []cell
	for _, r := range runs {
		out = append(out, r.cells...)
	}
	return out
}

func TestFlattenSuppressesStrandedSpacers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		slots []slot
		want  string
	}{
		{
			// The live bug: mpris with no player leaves "cpu │ ".
			name:  "spacer before an empty module",
			slots: []slot{{text: "cpu"}, {text: " │ ", spacer: true}, {text: ""}},
			want:  "cpu",
		},
		{
			name:  "spacer after an empty module",
			slots: []slot{{text: ""}, {text: " │ ", spacer: true}, {text: "clock"}},
			want:  "clock",
		},
		{
			// A trailing divider divides this side from the rest of the
			// bar; it faces nothing, not something empty.
			name:  "trailing spacer at the side edge survives",
			slots: []slot{{text: "ws"}, {text: " │ ", spacer: true}},
			want:  "ws │ ",
		},
		{
			name:  "leading spacer at the side edge survives",
			slots: []slot{{text: " │ ", spacer: true}, {text: "ws"}},
			want:  " │ ws",
		},
		{
			name:  "spacer between two live modules survives",
			slots: []slot{{text: "cpu"}, {text: " │ ", spacer: true}, {text: "clock"}},
			want:  "cpu │ clock",
		},
		{
			name: "spacer facing a live module past an empty one survives",
			slots: []slot{
				{text: "cpu"}, {text: " │ ", spacer: true}, {text: ""}, {text: "clock"},
			},
			want: "cpu │ clock",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lay := setup(t, "", c.slots)
			if got := runsText(lay.flatten(0)); got != c.want {
				t.Errorf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestFlattenGap(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		gap   string
		slots []slot
		want  string
	}{
		{
			name:  "off by default",
			gap:   "",
			slots: []slot{{text: "cpu"}, {text: "ram"}, {text: "clock"}},
			want:  "cpuramclock",
		},
		{
			name:  "between adjacent modules",
			gap:   " ",
			slots: []slot{{text: "cpu"}, {text: "ram"}, {text: "clock"}},
			want:  "cpu ram clock",
		},
		{
			// An explicit gap is the join; doubling it up is not wanted.
			name:  "never adjacent to a spacer",
			gap:   " ",
			slots: []slot{{text: "ws"}, {text: " │ ", spacer: true}, {text: "clock"}},
			want:  "ws │ clock",
		},
		{
			name:  "empty module does not leave a double gap",
			gap:   " ",
			slots: []slot{{text: "cpu"}, {text: ""}, {text: "clock"}},
			want:  "cpu clock",
		},
		{
			name:  "no leading or trailing gap",
			gap:   " ",
			slots: []slot{{text: "cpu"}},
			want:  "cpu",
		},
		{
			// `- gap: ""`: an empty spacer draws nothing but still stands
			// between its neighbours, so the automatic gap stays away.
			name:  "an empty spacer joins its neighbours",
			gap:   " ",
			slots: []slot{{text: "cpu"}, {text: "", spacer: true}, {text: "ram"}},
			want:  "cpuram",
		},
		{
			name:  "an explicit spacer overrides the gap width",
			gap:   " ",
			slots: []slot{{text: "cpu"}, {text: "   ", spacer: true}, {text: "ram"}},
			want:  "cpu   ram",
		},
		{
			// Spacers join what is actually adjacent on screen, so a
			// vanished module in between is simply skipped over — the same
			// rule a divider follows.
			name: "a joiner reaches past an empty module",
			gap:  " ",
			slots: []slot{
				{text: "cpu"}, {text: "", spacer: true}, {text: ""}, {text: "clock"},
			},
			want: "cpuclock",
		},
		{
			// With nothing live left to face, it strands like any spacer.
			name:  "a joiner facing only empty modules is dropped",
			gap:   " ",
			slots: []slot{{text: "cpu"}, {text: "", spacer: true}, {text: ""}},
			want:  "cpu",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lay := setup(t, c.gap, c.slots)
			if got := runsText(lay.flatten(0)); got != c.want {
				t.Errorf("got %q want %q", got, c.want)
			}
		})
	}
}

// A gap must not swallow clicks: it carries no module, and HitAt donates it
// to whichever neighbour the pointer leans toward.
func TestGapDonatesHitArea(t *testing.T) {
	t.Parallel()
	lay := setup(t, " ", []slot{{text: "cpu"}, {text: "ram"}})
	copy(lay.state[0], runsCells(lay.flatten(0)))

	const gapCol = 3 // "cpu" then the gap
	if lay.state[0][gapCol].hasMod {
		t.Fatalf("gap cell should carry no module")
	}
	hit, ok := lay.HitAt(gapCol, true)
	if !ok || hit.Index != 0 {
		t.Errorf("left half of the gap: got %+v ok=%v, want slot 0", hit, ok)
	}
	hit, ok = lay.HitAt(gapCol, false)
	if !ok || hit.Index != 1 {
		t.Errorf("right half of the gap: got %+v ok=%v, want slot 1", hit, ok)
	}
}

// tooltips must follow the same half-gap donation as clicks. the pointer
// gliding in from the left lands on the gap's right half first; if that
// finds no tooltip, the hover dedupe never asks again.
func TestGapDonatesTooltip(t *testing.T) {
	t.Parallel()
	lay := setup(t, " ", []slot{{text: "cpu"}, {text: "ram"}})
	tip := &module.TooltipContent{Lines: [][]module.TooltipSpan{{{Text: "tip"}}}}
	lay.SetSnapshot(0, 1, [][]module.Segment{{{Content: module.Text{S: "ram"}, Tooltip: tip}}})
	copy(lay.state[0], runsCells(lay.flatten(0)))

	const gapCol = 3
	if got, _, _, ok := lay.TooltipAtRow(gapCol, 0, false, 10); !ok || got != tip {
		t.Errorf("right half of the gap: got %v ok=%v, want ram's tooltip", got, ok)
	}
	if _, _, _, ok := lay.TooltipAtRow(gapCol, 0, true, 10); ok {
		t.Errorf("left half of the gap belongs to cpu, which has no tooltip")
	}
}

func TestIconsTakeTwoColumns(t *testing.T) {
	t.Parallel()
	lay := New(nil, nil, 20, config.BarSettings{}, config.Join{})
	for _, c := range []struct {
		s    string
		want []int
	}{
		{"\U000f057e", []int{2}},                 // md icon alone
		{"\U000f057e 50%", []int{2, 1, 1, 1, 1}}, // spaces after icons stay literal
		{"  5", []int{2, 1, 1, 1}},
		{"50", []int{2, 1, 1}},
		{" a", []int{1, 1, 1}}, // powerline is kitty's own, one cell
		{"a b", []int{1, 1, 1}},
	} {
		var got []int
		for _, ch := range lay.characters(c.s) {
			got = append(got, ch.Width)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: widths %v, want %v", c.s, got, c.want)
		}
		sum := 0
		for _, w := range c.want {
			sum += w
		}
		if w := lay.SegmentsWidth([]module.Segment{module.Txt(c.s)}); w != sum {
			t.Errorf("%q: SegmentsWidth %d, the cells take %d", c.s, w, sum)
		}

	}
}

func TestIconSpanCoversBothColumns(t *testing.T) {
	t.Parallel()
	lay := New(nil, nil, 20, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}}}, config.Join{})
	lay.SetSlotCounts(1, 0, 0)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities([]int{0}, nil, nil)
	lay.SetSnapshot(0, 0, [][]module.Segment{{module.Txt("\U000f057e")}})
	lay.layout()
	if c0, c1, ok := lay.Span(Hit{Side: 0, Index: 0}); !ok || c0 != 0 || c1 != 2 {
		t.Errorf("[%d,%d) ok=%v, want [0,2)", c0, c1, ok)
	}
	if h, ok := lay.HitAt(1, false); !ok || h.Side != 0 || h.Index != 0 {
		t.Errorf("second column of the icon hits %+v ok=%v", h, ok)
	}
}

func TestItemJoin(t *testing.T) {
	for _, tc := range []struct {
		gap               int
		hit               float64
		text, left, right string
	}{
		{1, 1, "aa bb", "a", "b"},
		{1, 0, "aa bb", "", ""},
		{-1, 1, "abb", "b", "b"},
	} {
		a, b := module.Txt("aa"), module.Txt("bb")
		a.Region, b.Region = "a", "b"
		join := module.Segment{Content: config.Join{Gap: module.Length{Value: tc.gap}, GapHit: tc.hit}}
		lay := vpadLayout(1, a, join, b)
		if got := runsText(lay.flatten(0)); got != tc.text {
			t.Errorf("got %q, want %q", got, tc.text)
		}
		for left, want := range map[bool]string{true: tc.left, false: tc.right} {
			if got, ok := lay.HitAt(2, left); !ok || got.Region != want {
				t.Errorf("gap %d hit %g left %v: got %+v, %v, want %q", tc.gap, tc.hit, left, got, ok, want)
			}
		}
	}
}
