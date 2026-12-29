// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"context"
	"image"
	"image/color"
	"time"

	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/draw/text"
	"go.rockorager.dev/vaxis"
)

// textCell marks a column carrying a rasterised complex-script run: idx is
// the column's place in the run, or -1 for an ellipsis column folded into it.
type textCell struct {
	icon, cutLeft, cutRight, ellipsis bool
	run                               *text.Run
	idx                               int
}

// runCells reserves the columns a complex run needs. They are ordinary blank
// cells, so their background, their underline and their hit metadata all
// still come from the terminal; only the ink is ours.
func runCells(r *text.Run, style vaxis.Style, hit Hit, hasMod, spacer bool) []cell {
	blank := vaxis.Cell{Character: blankChar, Style: style}
	out := make([]cell, 0, r.Cells())
	for i := range r.Cells() {
		out = append(out, cell{
			c: blank, hit: hit, hasMod: hasMod, isSpacer: spacer,
			txt: &textCell{run: r, idx: i},
		})
	}
	return out
}

// withEllipsisAfter appends the ellipsis, folding it into a complex run when
// the cut landed in one. Plain text keeps the terminal ellipsis, inheriting
// style, hit metadata, and effects from the cut cell so effects stay intact.
func (lay *Layout) withEllipsisAfter(cells []cell) []cell {
	out := clone(cells)
	if n := len(out); n > 0 {
		if lay.px == 0 && out[n-1].txt != nil {
			return append(out, lay.ellipsisFor(out[n-1])...)
		}
		return append(out, lay.plainEllipsisFor(out[n-1])...)
	}
	return append(out, lay.ellipsisCells...)
}

// withEllipsisBefore is withEllipsisAfter at the other end.
func (lay *Layout) withEllipsisBefore(cells []cell) []cell {
	if len(cells) > 0 {
		if lay.px == 0 && cells[0].txt != nil {
			return append(lay.ellipsisFor(cells[0]), cells...)
		}
		return append(lay.plainEllipsisFor(cells[0]), cells...)
	}
	return append(clone(lay.ellipsisCells), cells...)
}

func (lay *Layout) plainEllipsisFor(from cell) []cell {
	out := make([]cell, 0, len(lay.ellipsisCells))
	for _, e := range lay.ellipsisCells {
		c := from
		c.c.Character = e.c.Character
		c.advance = e.advance
		c.img = nil
		c.txt = nil
		out = append(out, c)
	}
	return out
}

// ellipsisCols is how wide the ellipsis gets next to from, whose text size it
// takes.
func (lay *Layout) ellipsisCols(from cell) int {
	if lay.px > 0 || from.txt != nil || from.c.Size == 0 {
		return lay.ellipsisWidth
	}
	return totalWidth(lay.plainEllipsisFor(from))
}

// ellipsisFor is the ellipsis handed to from's run as bare columns: the
// terminal writes nothing in them, and the rasteriser spends them on the
// ellipsis it draws inside the image. Trimming an already trimmed run folds
// again, which only ever moves columns between the two, never adds a second
// ellipsis.
func (lay *Layout) ellipsisFor(from cell) []cell {
	out := make([]cell, 0, len(lay.ellipsisCells))
	for _, e := range lay.ellipsisCells {
		c := from
		c.c.Character = vaxis.Character{Grapheme: " ", Width: e.c.Width}
		c.txt = &textCell{run: from.txt.run, idx: -1}
		out = append(out, c)
	}
	return out
}

// drawTextRun places one run's columns as a kitty graphic. The image is
// exactly the group's columns wide and run.Rows() rows tall, rasterised at the
// terminal's own em and baseline, so it lands on integer pixels with nothing
// to resample and nothing to centre.
func (lay *Layout) drawTextRun(win vaxis.Window, col, row int, group []cell) {
	cellW, cellH := lay.shaper.CellSize()
	if cellW <= 0 || cellH <= 0 || col < 0 || row < 0 {
		return
	}
	span := min(len(group), lay.width-col)
	if span <= 0 {
		return
	}

	run := group[0].txt.run
	runRows := run.Rows()
	if row+runRows > lay.rowCount() {
		runRows = max(lay.rowCount()-row, 1)
	}
	lo, hi := -1, -1
	for _, c := range group[:span] {
		if c.txt.idx < 0 {
			continue
		}
		if lo < 0 {
			lo = c.txt.idx
		}
		hi = c.txt.idx
	}
	if lo == 0 && hi == run.Cells()-1 && span == run.Cells() &&
		lay.paintStrips(win, cellPx{cellW, cellH}, run, span*cellW, col*cellW, row, 0) {
		return
	}
	// A second trim can leave the ellipsis columns standing with none of the
	// text they were cutting short; draw the ellipsis alone rather than a gap.
	fg := lay.fgOf(group[0].c.Style)
	var img *image.NRGBA
	var key string
	if lo < 0 {
		img, key = run.Ellipsis(span, fg)
	} else {
		img, key = run.Image(span, lo > 0, hi < run.Cells()-1, fg)
	}
	if img == nil {
		return
	}

	cacheKey := imgKey{key: key, w: cellW, h: cellH * runRows}
	k := lay.cachedPixels(win, cacheKey, func() image.Image { return img })
	k.Draw(win.New(col, row, span, runRows))
}

// fgOf is the colour a run's ink takes. A rasterised run needs real rgb where
// a cell only needs a terminal colour, so indexed and default colours have to
// be asked about. That is a round trip, and doing it from the render loop can
// deadlock vaxis, so a miss draws in a placeholder and repaints once the
// answer is in.
func (lay *Layout) fgOf(st vaxis.Style) color.NRGBA {
	ink := lay.inkOf(st)
	if st.Attribute&vaxis.AttrDim != 0 {
		ink.A = dimAlpha
	}
	return ink
}

// dimAlpha is kitty's default dim_opacity, 0.4
const dimAlpha = 102

func (lay *Layout) inkOf(st vaxis.Style) color.NRGBA {
	c := st.Foreground
	if st.Attribute&vaxis.AttrReverse != 0 {
		c = st.Background
	}
	if p := c.Params(); len(p) == 3 {
		return color.NRGBA{R: p[0], G: p[1], B: p[2], A: 0xff}
	}

	if v, ok := lay.lookupColor(c); ok {
		return v
	}
	return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
}

func (lay *Layout) iconPalette(st vaxis.Style, semantic bool) icon.Palette {
	fg := lay.fgOf(st)
	if !semantic {
		return icon.Palette{Foreground: fg}
	}
	p := icon.DefaultPalette(fg)
	p.Resolve(func(c vaxis.Color) vaxis.Color {
		value, known := lay.lookupColor(c)
		if !known {
			return vaxis.ColorDefault
		}
		return vaxis.RGBColor(value.R, value.G, value.B)
	})
	return p
}

// Color is c in RGB, known false until kitty has answered for a palette or
// default colour. The answer posts a Redraw.
func (lay *Layout) Color(c vaxis.Color) (rgb color.NRGBA, known bool) { return lay.lookupColor(c) }

func (lay *Layout) lookupColor(c vaxis.Color) (color.NRGBA, bool) {
	lay.colorMu.Lock()
	defer lay.colorMu.Unlock()
	if v, ok := lay.colorCache[c]; ok {
		return v, true
	}
	if !lay.colorPending[c] {
		lay.colorPending[c] = true
		go lay.resolveColor(c, lay.colorRevision)
	}
	return color.NRGBA{}, false
}

func (lay *Layout) resolveColor(c vaxis.Color, revision uint64) {
	vx := lay.term
	if vx == nil {
		return
	}
	p := askColor(func(ctx context.Context) vaxis.Color {
		if len(c.Params()) == 0 {
			return vx.QueryForegroundContext(ctx)
		}
		return vx.QueryColorContext(ctx, c)
	}, func() bool {
		lay.colorMu.Lock()
		defer lay.colorMu.Unlock()
		return revision != lay.colorRevision
	})
	if p == nil {
		return
	}
	lay.colorMu.Lock()
	if revision != lay.colorRevision {
		lay.colorMu.Unlock()
		return
	}
	lay.colorCache[c] = color.NRGBA{R: p[0], G: p[1], B: p[2], A: 0xff}
	lay.colorMu.Unlock()
	vx.PostEvent(vaxis.Redraw{})
}

const (
	colorTries = 60
	colorPause = 100 * time.Millisecond
)

// askColor repeats a query until it's answered or stale. kitty can take more
// than a second on a cold start, while it compiles shaders.
func askColor(query func(context.Context) vaxis.Color, stale func() bool) []uint8 {
	for range colorTries {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		p := query(ctx).Params()
		cancel()
		if len(p) == 3 {
			return p
		}
		if stale() {
			return nil
		}
		time.Sleep(colorPause)
	}
	return nil
}

// ForgetColors drops the resolved palette. Call on a theme change: the
// terminal's answers to those queries have just changed.
func (lay *Layout) ForgetColors() {
	lay.colorMu.Lock()
	lay.colorRevision++
	clear(lay.colorCache)
	clear(lay.colorPending)
	lay.colorMu.Unlock()
	// Rasterised runs bake a resolved fg into the image key, so cached
	// cells are keyed on colours that no longer exist.
	lay.Invalidate()
	lay.evictUnseen = true
}
