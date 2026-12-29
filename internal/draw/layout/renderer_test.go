// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

// drawBar lays three sides out into an offscreen window and returns the row
// as a string, which is what the terminal would have shown.
func drawBar(t *testing.T, cols int, order []string, left, mid, right string) string {
	t.Helper()
	win := vaxis.NewOffscreenWindow(cols, 1)

	lay := New(win.Vx, nil, cols, config.BarSettings{Overflow: config.OverflowSettings{Priority: order, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}, ShrinkMin: 3}}, config.Join{})
	lay.SetSlotCounts(1, 1, 1)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities([]int{0}, []int{0}, []int{0})
	for side, text := range []string{left, mid, right} {
		lay.SetSnapshot(side, 0, [][]module.Segment{{{Content: module.Text{S: text}}}})
	}
	lay.Render(win)

	var b strings.Builder
	for col := range cols {
		g := win.Vx.Cell(col, 0).Grapheme
		if g == "" {
			g = " "
		}
		b.WriteString(g)
	}
	return b.String()
}

// A middle block belongs in the middle. It used to go hunting for free columns
// anywhere in the bar once its own span was covered, which dropped the clock
// next to the tray and spent room the fitting pass had already promised the
// right side.
func TestMiddleStaysInTheMiddle(t *testing.T) {
	t.Parallel()
	const cols = 40
	const order = "left,middle,right"

	tests := []struct {
		name string
		left string
	}{
		{"clear of the middle", "aaaa"},
		{"over the middle's left half", strings.Repeat("a", 20)},
		{"covering the middle entirely", strings.Repeat("a", 30)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := drawBar(t, cols, strings.Split(order, ","), tt.left, "CLOCK", "rrrrrrr")

			// The right side keeps its columns in every case: nothing may be
			// drawn past where the middle's own span ends.
			if !strings.HasSuffix(strings.TrimRight(got, " "), "rrrrrrr") {
				t.Errorf("right side was eaten: %q", got)
			}
			if i := strings.Index(got, "CLOCK"); i >= 0 {
				mid := i + len("CLOCK")/2
				if mid < cols/2-3 || mid > cols/2+3 {
					t.Errorf("clock centred on column %d of %d: %q", mid, cols, got)
				}
			}
			t.Logf("%q", got)
		})
	}
}

// With the middle first in the truncate order it keeps its columns outright
// and the left is the side that gives way, which is the setting to reach for
// when the clock must always be there.
func TestMiddleFirstKeepsItsColumns(t *testing.T) {
	t.Parallel()
	const cols = 40
	got := drawBar(t, cols, []string{"middle", "left", "right"},
		strings.Repeat("a", 30), "CLOCK", "rrrrrrr")
	if !strings.Contains(got, "CLOCK") {
		t.Errorf("clock gone: %q", got)
	}
	if !strings.Contains(got, "…") {
		t.Errorf("left side was not trimmed against the clock: %q", got)
	}
	t.Logf("%q", got)
}

// Laid-out cells are cached per slot and detail level. A new snapshot for a
// slot has to drop that slot's entry, or the bar keeps drawing the old text
// forever.
func TestSnapshotInvalidatesCachedCells(t *testing.T) {
	t.Parallel()
	const cols = 20
	win := vaxis.NewOffscreenWindow(cols, 1)

	lay := New(win.Vx, nil, cols, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}, ShrinkMin: 3}}, config.Join{})
	lay.SetSlotCounts(1, 0, 0)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities([]int{0}, nil, nil)

	read := func() string {
		lay.Render(win)
		var b strings.Builder
		for col := range cols {
			g := win.Vx.Cell(col, 0).Grapheme
			if g == "" {
				g = " "
			}
			b.WriteString(g)
		}
		return strings.TrimRight(b.String(), " ")
	}

	lay.SetSnapshot(0, 0, [][]module.Segment{{{Content: module.Text{S: "before"}}}})
	if got := read(); got != "before" {
		t.Fatalf("first frame = %q, want %q", got, "before")
	}

	lay.SetSnapshot(0, 0, [][]module.Segment{{{Content: module.Text{S: "after"}}}})
	if got := read(); got != "after" {
		t.Fatalf("second frame = %q, want %q; cached cells went stale", got, "after")
	}
}

// Stepping a slot down its ladder and back up must not serve the narrow
// level's cells at the wide level.
func TestLevelsAreCachedApart(t *testing.T) {
	t.Parallel()
	const wide = 40
	win := vaxis.NewOffscreenWindow(wide, 1)

	lay := New(win.Vx, nil, wide, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}, ShrinkMin: 3}}, config.Join{})
	lay.SetSlotCounts(1, 0, 0)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities([]int{0}, nil, nil)
	lay.SetSnapshot(0, 0, [][]module.Segment{
		{{Content: module.Text{S: "a-very-long-label"}}},
		{{Content: module.Text{S: "short"}}},
	})

	read := func(cols int) string {
		lay.Render(win)
		var b strings.Builder
		for col := range cols {
			g := win.Vx.Cell(col, 0).Grapheme
			if g == "" {
				g = " "
			}
			b.WriteString(g)
		}
		return strings.TrimRight(b.String(), " ")
	}

	if got := read(wide); got != "a-very-long-label" {
		t.Fatalf("wide = %q", got)
	}
	lay.Resize(8)
	if got := read(8); got != "short" {
		t.Fatalf("narrow = %q, want the stepped-down level", got)
	}
	lay.Resize(wide)
	if got := read(wide); got != "a-very-long-label" {
		t.Fatalf("widened back = %q, want the wide level again", got)
	}
}

// The point of splitting layout from paint: what the bar decided to show is
// settled before any window exists, so it can be read back with no terminal,
// no font and no compositor in the way.
func TestLayoutFillsTheRowWithoutAWindow(t *testing.T) {
	t.Parallel()
	lay := New(nil, nil, 20, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}, Ellipsis: config.Toggle[config.Ellipsis]{On: true, Val: config.Ellipsis{Text: "…"}}, ShrinkMin: 3}}, config.Join{})
	lay.SetSlotCounts(1, 0, 1)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities([]int{0}, nil, []int{0})
	lay.SetSnapshot(0, 0, [][]module.Segment{{module.Txt("cpu")}})
	lay.SetSnapshot(2, 0, [][]module.Segment{{module.Txt("12:00")}})

	lay.layout()

	row := ""
	for col := range 20 {
		row += lay.state[0][col].c.Grapheme
	}
	if want := "cpu            12:00"; row != want {
		t.Errorf("row = %q, want %q", row, want)
	}

	// And the hit table came with it: the left slot answers for its own
	// columns, the right slot for its own, the gap between for neither.
	if hit, ok := lay.HitAt(0, true); !ok || hit.Side != 0 || hit.Index != 0 {
		t.Errorf("column 0: got %+v ok=%v, want left slot 0", hit, ok)
	}
	if hit, ok := lay.HitAt(19, false); !ok || hit.Side != 2 || hit.Index != 0 {
		t.Errorf("column 19: got %+v ok=%v, want right slot 0", hit, ok)
	}
	if _, ok := lay.HitAt(8, true); ok {
		t.Error("empty column claimed a module")
	}
}

func TestSpanIsTheColumnsAModuleWasDrawnIn(t *testing.T) {
	t.Parallel()
	lay := New(nil, nil, 20, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}}}, config.Join{})
	lay.SetSlotCounts(1, 0, 1)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities([]int{0}, nil, []int{0})
	lay.SetSnapshot(0, 0, [][]module.Segment{{module.Txt("cpu")}})
	lay.SetSnapshot(2, 0, [][]module.Segment{{module.Txt("12:00")}})
	lay.layout()

	if c0, c1, ok := lay.Span(Hit{Side: 0, Index: 0}); !ok || c0 != 0 || c1 != 3 {
		t.Errorf("left: [%d,%d) ok=%v, want [0,3)", c0, c1, ok)
	}
	if c0, c1, ok := lay.Span(Hit{Side: 2, Index: 0}); !ok || c0 != 15 || c1 != 20 {
		t.Errorf("right: [%d,%d) ok=%v, want [15,20)", c0, c1, ok)
	}
	if _, _, ok := lay.Span(Hit{Side: 1, Index: 0}); ok {
		t.Error("a slot that drew nothing has a span")
	}
}

func TestIconBadgeSpillsIntoVerticalPadding(t *testing.T) {
	for _, tc := range []struct {
		name              string
		top, bottom, y, h int
	}{
		{"centered", 6, 6, 3, 24},
		{"uneven padding", 8, 4, 5, 24},
		{"clip at top", 1, 11, 0, 22},
		{"clip at bottom", 11, 1, 8, 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			win := vaxis.NewOffscreenWindowPixels(2, 1, 12, 30)
			lay := &Layout{icons: make(map[imgKey]iconEntry)}
			ic := &imgCell{
				img: image.NewNRGBA(image.Rect(0, 0, 24, 24)), fit: image.Rect(0, 3, 24, 21),
				span: 2, box: 2, padT: tc.top, padB: tc.bottom,
			}
			lay.drawIcon(win, 0, 0, ic, cellPx{12, 30})
			if len(lay.icons) != 1 {
				t.Fatalf("got %d graphics, want 1", len(lay.icons))
			}
			for _, entry := range lay.icons {
				w, h := entry.img.PixelSize()
				if entry.at != image.Pt(0, tc.y) || w != 24 || h != tc.h {
					t.Errorf("got %dx%d at %v, want 24x%d at (0,%d)", w, h, entry.at, tc.h, tc.y)
				}
			}
		})
	}
}

func TestIconCacheTracksSpillHeight(t *testing.T) {
	win := vaxis.NewOffscreenWindowPixels(2, 2, 12, 18)
	lay := &Layout{icons: make(map[imgKey]iconEntry)}
	ic := &imgCell{
		img: image.NewNRGBA(image.Rect(0, 0, 24, 24)), fit: image.Rect(0, 3, 24, 21),
		span: 2, box: 2, va: module.VAlignTop,
	}
	for _, rows := range []int{1, 2} {
		ic.rows = rows
		lay.drawIcon(win, 0, 0, ic, cellPx{12, 18})
	}
	if len(lay.icons) != 2 {
		t.Fatal("reused the one-row crop for a two-row slot")
	}
}

func TestIconCacheRetainsToggledIconsAndEvictsLRU(t *testing.T) {
	t.Parallel()
	win := vaxis.NewOffscreenWindowPixels(20, 1, 8, 16)
	lay := New(win.Vx, nil, 20, config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"left", "middle", "right"}}}, config.Join{})
	cp := cellPx{w: 8, h: 16}
	pix := image.NewNRGBA(image.Rect(0, 0, 16, 16))

	touch := func(name string, size cellPx) *vaxis.KittyImage {
		lay.iconFrame++
		k := imgKey{key: name, w: size.w, h: size.h}
		entry, ok := lay.icons[k]
		if !ok {
			entry = iconEntry{img: win.Vx.NewKittyPixels(pix)}
		}
		entry.lastFrame = lay.iconFrame
		lay.icons[k] = entry
		lay.pruneIcons(size)
		return entry.img
	}

	// toggling A -> B -> A reuses the same cached image
	imgA := touch("a", cp)
	_ = touch("b", cp)
	if len(lay.icons) != 2 {
		t.Fatalf("cached icons after toggle = %d, want 2", len(lay.icons))
	}
	if got := touch("a", cp); got != imgA {
		t.Fatal("toggled icon was not reused from cache")
	}

	// exceeding cap evicts oldest unseen entries while keeping newest
	for i := range iconCacheCap + 5 {
		touch(fmt.Sprintf("k%d", i), cp)
	}
	if len(lay.icons) != iconCacheCap {
		t.Fatalf("cached icons = %d, want cap %d", len(lay.icons), iconCacheCap)
	}
	if _, ok := lay.icons[imgKey{key: "b", w: cp.w, h: cp.h}]; ok {
		t.Fatal("oldest unseen icon was not evicted")
	}
	lastKey := imgKey{key: fmt.Sprintf("k%d", iconCacheCap+4), w: cp.w, h: cp.h}
	if _, ok := lay.icons[lastKey]; !ok {
		t.Fatal("most recent icon was evicted")
	}

	// cell resize flushes unseen entries from the old cell size
	cp2 := cellPx{w: 10, h: 20}
	touch("resized", cp2)
	if len(lay.icons) != 1 {
		t.Fatalf("icons after cell resize = %d, want 1", len(lay.icons))
	}
}

func TestBlockScratchReleasesOldCells(t *testing.T) {
	lay := benchBar(240)
	lay.layout()
	old := lay.scratch[left]
	lay.SetSnapshot(0, 1, [][]module.Segment{segs("X")})
	lay.layout()
	short := lay.scratch[left]
	if len(short) == 0 || len(short) >= len(old) || &short[0] != &old[0] {
		t.Fatal("shorter title did not reuse the left row")
	}
	for _, c := range old[len(short):] {
		if c.hasMod || c.c.Grapheme != "" || c.txt != nil || c.img != nil {
			t.Fatal("old cells retained past the shorter row")
		}
	}
	lay.Invalidate()
	for _, side := range lay.scratch {
		if side != nil {
			t.Fatal("scratch survived invalidation")
		}
	}
}

func TestIconCacheKeepsVisibleOverflow(t *testing.T) {
	win := vaxis.NewOffscreenWindowPixels(20, 1, 8, 16)
	lay := &Layout{icons: make(map[imgKey]iconEntry), iconFrame: 2}
	for i := range iconCacheCap + 1 {
		lay.icons[imgKey{w: i}] = iconEntry{img: win.Vx.NewKittyPixels(image.NewNRGBA(image.Rect(0, 0, 1, 1))), lastFrame: 2}
	}
	lay.pruneIcons(cellPx{8, 16})
	if len(lay.icons) != iconCacheCap+1 {
		t.Fatal("evicted a visible graphic")
	}
	stale := imgKey{w: 12}
	e := lay.icons[stale]
	e.lastFrame = 1
	lay.icons[stale] = e
	lay.pruneIcons(cellPx{8, 16})
	if _, ok := lay.icons[stale]; ok || len(lay.icons) != iconCacheCap {
		t.Fatal("failed to evict the stale graphic")
	}
}

func TestTrayIconUsesResolvedItemStyle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test-symbolic.svg")
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16"/></svg>`), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := icon.Load(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	win := vaxis.NewOffscreenWindowPixels(2, 1, 8, 16)
	lay := New(nil, nil, 2, config.BarSettings{}, config.Join{})
	lay.colorCache[vaxis.ColorDefault] = color.NRGBA{R: 1, G: 2, B: 3, A: 255}
	style := vaxis.Style{Background: vaxis.RGBColor(4, 5, 6)}
	for _, attr := range []vaxis.AttributeMask{0, vaxis.AttrReverse, 0} {
		style.Attribute = attr
		cells := imageCells(module.Image{Img: src, Key: path, Cells: 2}, style, Hit{}, false, 1)
		lay.drawIcon(win, 0, 0, cells[0].img, cellPx{8, 16})
	}
	if len(lay.icons) != 2 {
		t.Fatalf("expected two variants, got %d", len(lay.icons))
	}
	for key := range lay.icons {
		fg := key.palette.Foreground
		if fg != lay.colorCache[vaxis.ColorDefault] && fg != (color.NRGBA{R: 4, G: 5, B: 6, A: 255}) {
			t.Errorf("wrong palette %v", fg)
		}
	}
}

func TestIconWaitsForCellMetrics(t *testing.T) {
	lay := &Layout{icons: make(map[imgKey]iconEntry)}
	ic := &imgCell{span: 2, img: image.NewRGBA(image.Rect(0, 0, 16, 16))}
	for _, size := range []cellPx{{21, 0}, {0, 30}, {0, 0}, {21, 30}} {
		win := vaxis.NewOffscreenWindowPixels(2, 1, size.w, size.h)
		lay.drawIcon(win, 0, 0, ic, size)
		if (len(lay.icons) == 1) != (size.w > 0 && size.h > 0) {
			t.Fatalf("size %v cached %d icons", size, len(lay.icons))
		}
	}
}
