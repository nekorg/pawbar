// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

func TestRasterModesOnReload(t *testing.T) {
	sh := readyTestShaper(t)
	for _, tc := range []struct {
		name                  string
		seg                   module.Segment
		rows                  int
		complex, layout, full bool
	}{
		{"script", module.Txt("हिन्दी"), 1, true, true, true},
		{"padding", module.Segment{Content: module.Text{S: "VOL"}, PadLeftPx: 3}, 1, false, true, true},
		{"font", module.Segment{Content: module.Text{S: "Fri"}, Font: &module.FontSpec{Proportional: true}}, 1, false, true, true},
		{"center", module.Txt("Fri"), 2, false, true, true},
		{"plain", module.Txt("Fri"), 1, false, false, true},
		{"kitty size", module.Segment{Content: module.Text{S: "Fri"}, TextSize: vaxis.Scaled(2, 0)}, 2, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := config.BarSettings{
				Layout:   config.LayoutSettings{Rows: tc.rows},
				Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}},
			}
			lay := New(nil, sh, 40, settings, config.Join{})
			lay.SetSlotCounts(1, 0, 0)
			tc.seg.Style.Foreground = vaxis.RGBColor(200, 200, 200)
			lay.SetSnapshot(0, 0, [][]module.Segment{{tc.seg}})
			for _, step := range []struct {
				mode config.RasterMode
				want bool
			}{
				{config.RasterComplex, tc.complex},
				{config.RasterLayout, tc.layout},
				{config.RasterFull, tc.full},
				{config.RasterOff, false},
				{config.RasterComplex, tc.complex},
			} {
				settings.Text.Rasterize = step.mode
				lay.Configure(40, settings, config.Join{})
				lay.layout()
				left, right, ok := lay.Span(Hit{Side: 0, Index: 0})
				if !ok {
					t.Fatalf("%s: missing text", step.mode)
				}
				if width := lay.SegmentsWidth([]module.Segment{tc.seg}); width != right-left {
					t.Errorf("%s: measured %d columns, drew %d", step.mode, width, right-left)
				}
				raster := false
				for _, c := range lay.state[0] {
					raster = raster || c.txt != nil
				}
				if raster != step.want {
					t.Errorf("%s: rasterized = %v, want %v", step.mode, raster, step.want)
				}
			}
		})
	}
}

// The shaper comes up in the background and may never come up at all (no
// kitty, no fonts). Layout has to keep working meanwhile, falling back to
// what the terminal makes of the text.
func TestComplexTextFallsBackToPlainCells(t *testing.T) {
	t.Parallel()
	lay := New(nil, nil, 200, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}}, config.Join{})

	const text = "ab हिन्दी cd"
	cells := lay.textToCells(text, vaxis.Style{}, Hit{}, true, false)
	if len(cells) == 0 {
		t.Fatal("no cells for complex text")
	}
	for i, c := range cells {
		if c.txt != nil {
			t.Fatalf("cell %d carries a run with no shaper up", i)
		}
	}
	if got, want := totalWidth(cells), lay.SegmentsWidth([]module.Segment{{Content: module.Text{S: text}}}); got != want {
		t.Errorf("width %d from cells, %d from SegmentsWidth", got, want)
	}
}

// Folding the ellipsis into a run is only for run columns; ordinary text
// still gets the ellipsis the terminal draws.
func TestEllipsisStaysPlainWithoutARun(t *testing.T) {
	t.Parallel()
	lay := New(nil, nil, 200, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}}}, config.Join{})

	cells := lay.textToCells("abcdef", vaxis.Style{}, Hit{}, true, false)
	got := lay.withEllipsisAfter(cells)
	if len(got) != len(cells)+len(lay.ellipsisCells) {
		t.Fatalf("got %d cells, want %d", len(got), len(cells)+len(lay.ellipsisCells))
	}
	last := got[len(got)-1]
	if last.txt != nil {
		t.Error("ellipsis was folded into a run that does not exist")
	}
	if last.c.Grapheme != "…" {
		t.Errorf("last cell is %q, want the ellipsis", last.c.Grapheme)
	}
	// The source must not have been written through.
	if len(cells) > 0 && cells[len(cells)-1].c.Grapheme != "f" {
		t.Error("withEllipsisAfter wrote into its argument")
	}
}

func TestAskColorRepeatsUntilAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		late := func(ctx context.Context) vaxis.Color {
			if calls++; calls < 4 {
				<-ctx.Done()
				return 0
			}
			return vaxis.RGBColor(1, 2, 3)
		}
		if p := askColor(late, func() bool { return false }); !slices.Equal(p, []uint8{1, 2, 3}) || calls != 4 {
			t.Errorf("got %v after %d queries", p, calls)
		}
		calls = 0
		none := func(context.Context) vaxis.Color { calls++; return 0 }
		if p := askColor(none, func() bool { return calls == 2 }); p != nil || calls != 2 {
			t.Errorf("stale query: got %v after %d queries", p, calls)
		}
		calls = 0
		if p := askColor(none, func() bool { return false }); p != nil || calls != colorTries {
			t.Errorf("no answer: got %v after %d queries", p, calls)
		}
	})
}
