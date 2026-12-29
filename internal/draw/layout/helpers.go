// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

func anchorOf(s string) anchor {
	switch s {
	case "left":
		return left
	case "middle":
		return middle
	default:
		return right
	}
}

// buildBlocks flattens the snapshots into one cell grid per side, ordered
// by truncation priority, with elastic segments already shrunk to fit.
func (lay *Layout) buildBlocks() []block {
	runs := lay.fit()
	nrows := lay.rowCount()

	blocks := make([]block, 0, 3)
	for _, name := range lay.truncOrder {
		rows := make([][]cell, nrows)
		side := anchorOf(name)
		if nrows == 1 {
			rows[0] = lay.scratch[side][:0]
		}
		for _, r := range runs[side] {
			if len(r.grid) == nrows {
				for row := range nrows {
					rows[row] = append(rows[row], r.grid[row]...)
				}
				continue
			}
			rows[0] = append(rows[0], r.cells...)
			for row := 1; row < nrows; row++ {
				rows[row] = append(rows[row], blankRowLike(r.cells)...)
			}
		}
		if nrows == 1 {
			if cap(rows[0]) <= max(512, 2*lay.width) {
				if old := lay.scratch[side]; len(old) > len(rows[0]) {
					clear(old[len(rows[0]):])
				}
				lay.scratch[side] = rows[0]
			} else {
				lay.scratch[side] = nil
			}
		}
		for _, row := range rows {
			lay.resolveNeighbors(row)
		}
		blocks = append(blocks, block{rows: rows, side: side})
	}
	return blocks
}

func blankCellFrom(src cell) cell {
	st := vaxis.Style{Background: src.c.Background}
	return cell{
		c:         vaxis.Cell{Character: blankChar, Style: st},
		advance:   src.advance,
		hit:       src.hit,
		hasMod:    src.hasMod,
		isSpacer:  src.isSpacer,
		gap:       src.gap,
		jpos:      src.jpos,
		jw:        src.jw,
		jhit:      src.jhit,
		glowWhole: src.glowWhole,
		fx:        src.fx,
		glow:      src.glow,
		groups:    src.groups,
		active:    src.active,
		tooltip:   src.tooltip,
	}
}

// builds a 1-row blank filler strip matching the column width and metadata of src.
func blankRowLike(src []cell) []cell {
	if len(src) == 0 {
		return nil
	}
	out := make([]cell, 0, len(src))
	for _, c := range src {
		if c.advance != 0 {
			blank := blankCellFrom(c)
			blank.padL, blank.padR = c.padL, c.padR
			out = append(out, blank)
			continue
		}
		cols := cellCols(c)
		if cols <= 0 {
			continue
		}
		b := blankCellFrom(c)
		for k := 0; k < cols; k++ {
			bc := b
			bc.jpos += k
			if k == 0 {
				bc.insetL = c.insetL
				bc.padL = c.padL
			}
			if k == cols-1 {
				bc.insetR = c.insetR
				bc.padR = c.padR
			}
			out = append(out, bc)
		}
	}
	return out
}

// keep elastic runs separate so each can shrink independently.
func (lay *Layout) flatten(side int) []run {
	visible := lay.visibleSlots(side)
	if len(visible) == 0 {
		return nil
	}

	out := make([]run, 0, 2*len(visible)-1)
	var prevPath []int
	prevSpacer := false

	for i, idx := range visible {
		curPath := lay.slotGroupsOf(side, idx)
		spacer := lay.isSpacer(side, idx)

		if i == 0 {
			for d := range curPath {
				if pad := lay.groupPadCells(side, curPath[d], false, curPath[:d+1]); len(pad) > 0 {
					out = append(out, run{cells: pad})
				}
			}
		} else {
			lcp := commonPrefixLen(prevPath, curPath)
			for d := len(prevPath) - 1; d >= lcp; d-- {
				if pad := lay.groupPadCells(side, prevPath[d], true, prevPath[:d+1]); len(pad) > 0 {
					out = append(out, run{cells: pad})
				}
			}
			if !prevSpacer && !spacer {
				out = lay.appendJoin(out, side, lay.joinFor(curPath[:lcp]), curPath[:lcp], nil, -1)
			}
			for d := lcp; d < len(curPath); d++ {
				if pad := lay.groupPadCells(side, curPath[d], false, curPath[:d+1]); len(pad) > 0 {
					out = append(out, run{cells: pad})
				}
			}
		}

		if j := lay.joinAt(side, idx); j != nil {
			out = lay.appendJoin(out, side, *j, curPath, nil, -1)
		} else {
			out = append(out, lay.slotRuns(side, idx, spacer)...)
		}
		prevPath, prevSpacer = curPath, spacer
	}

	for d := len(prevPath) - 1; d >= 0; d-- {
		if pad := lay.groupPadCells(side, prevPath[d], true, prevPath[:d+1]); len(pad) > 0 {
			out = append(out, run{cells: pad})
		}
	}
	return out
}

func commonPrefixLen(a, b []int) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

func (lay *Layout) slotGroupsOf(side, idx int) []int {
	if side < 0 || side > 2 || idx < 0 || idx >= len(lay.slotGroups[side]) {
		return nil
	}
	return lay.slotGroups[side][idx]
}

func (lay *Layout) slotHiddenByDrawer(side, idx int) bool {
	for _, gid := range lay.slotGroupsOf(side, idx) {
		g := lay.groupByID[gid]
		if g == nil || g.Drawer == nil || lay.drawerOpen[gid] {
			continue
		}
		if idx < g.LeaderFirst || idx >= g.LeaderLast {
			return true
		}
	}
	return false
}

func (lay *Layout) groupPadCells(side, gid int, rightEdge bool, groups []int) []cell {
	g := lay.groupByID[gid]
	if g == nil {
		return nil
	}
	edge := g.Padding.Left
	if rightEdge {
		edge = g.Padding.Right
	}
	if edge.Value <= 0 {
		return nil
	}
	hit := Hit{Side: side, Index: -1, Group: gid, Shape: lay.GroupCursor(gid)}
	if lay.px > 0 {
		c := pixelBlank(lay.length(edge), g.Style, hit, false, false)
		c.groups = groups
		if edge.Px {
			if rightEdge {
				c.padR = c.advance
			} else {
				c.padL = c.advance
			}
		}
		return []cell{c}
	}
	if !edge.Px {
		cells := lay.plainCells(strings.Repeat(" ", edge.Value), g.Style, hit, false, false)
		for i := range cells {
			cells[i].groups = groups
		}
		return cells
	}
	padPx := lay.padPxPhys(edge.Value)
	cw := 8
	if lay.shaper != nil {
		if w, _ := lay.shaper.CellSize(); w > 0 {
			cw = w
		}
	}
	n := (padPx + cw - 1) / cw
	cells := lay.plainCells(strings.Repeat(" ", n), g.Style, hit, false, false)
	for i := range cells {
		cells[i].groups = groups
	}
	if rightEdge {
		cells[len(cells)-1].insetR = max(n*cw-padPx, 0)
		cells[len(cells)-1].padR = padPx
	} else {
		cells[0].insetL = max(n*cw-padPx, 0)
		cells[0].padL = padPx
	}
	return cells
}

// joinFor is the spacing between two slots whose shared groups are
// sharedGroups: the innermost group's, else the side's.
func (lay *Layout) joinFor(sharedGroups []int) config.Join {
	for i := len(sharedGroups) - 1; i >= 0; i-- {
		if g := lay.groupByID[sharedGroups[i]]; g != nil {
			return g.Join
		}
	}
	return lay.sideJoin
}

// appendJoin lays j out after out: gap, then separator and a second gap
// when there is a separator. a negative gap eats into what came before,
// the later cells winning.
func (lay *Layout) appendJoin(out []run, side int, j config.Join, groups []int, item *module.Segment, idx int) []run {
	if j.Empty() {
		return out
	}
	inner := 0
	if len(groups) > 0 {
		inner = groups[len(groups)-1]
	}
	hit := Hit{Side: side, Index: idx, Group: inner, Shape: lay.GroupCursor(inner)}
	var cells []cell
	row, off, rows := 0, 0, lay.rowCount()
	if len(j.Sep) > 0 && (rows > 1 || lay.px > 0) {
		measure := lay.vPadRows
		if lay.px > 0 {
			measure = lay.vPadPx
		}
		top, bottom := lay.groupVPad(groups, lay.px > 0)
		top += measure(j.SepPad.Top)
		bottom += measure(j.SepPad.Bottom)
		if item != nil {
			top += measure(item.BoxTop)
			bottom += measure(item.BoxBottom)
		}
		if lay.px > 0 {
			ch := lay.cellHPx()
			row, off = top/ch, top%ch
			if top+bottom >= rows*ch {
				row = -1
			}
		} else if top+bottom >= rows {
			row = -1
		} else {
			row = top
		}
	}
	if lay.px > 0 {
		cells = lay.pixelJoinCells(j, hit, off, min(2, rows-row))
	} else {
		out, cells = lay.gridJoinCells(out, j, hit)
	}
	if len(cells) == 0 {
		return out
	}
	w := totalWidth(cells)
	pos := 0
	for i := range cells {
		if item != nil {
			cells[i].hasMod, cells[i].isSpacer = true, false
			cells[i].hit.Shape = item.Shape
			cells[i].glow, cells[i].glowWhole = item.HoverGlow, item.GlowWhole
			if cells[i].fx == nil {
				cells[i].fx = item.Effects
			}
		}
		cells[i].gap = true
		cells[i].groups = groups
		cells[i].jpos, cells[i].jw, cells[i].jhit = pos, w, j.GapHit
		pos += cellCols(cells[i])
	}
	r := run{cells: cells}
	if row != 0 || off != 0 {
		r.grid = rowsAt(cells, rows, row)
		r.cells = r.grid[0]
	}
	return append(out, r)
}

func (lay *Layout) gridJoinCells(out []run, j config.Join, hit Hit) ([]run, []cell) {
	var cells []cell
	cw := lay.cellPx()
	gapPx := j.Gap.Value
	if !j.Gap.Px {
		gapPx *= cw
	} else {
		gapPx = lay.padPxPhys(abs(gapPx)) * sign(gapPx)
	}

	gap := func(extendLeft bool) {
		if gapPx < 0 {
			n := lay.pxCells(-gapPx)
			if w := totalWidth(cells); w > n {
				cells = trimCols(cells, n)
			} else {
				cells = nil
				out = trimTail(out, n-w)
			}
			return
		}
		n := lay.pxCells(gapPx)
		if n == 0 {
			return
		}
		g := lay.plainCells(strings.Repeat(" ", n), j.GapStyle, hit, false, true)
		if slack := n*cw - gapPx; extendLeft && slack > 0 {
			// stretch the left neighbour's effects over the rounding so the
			// distance between their shapes is the px asked for
			if prev, ok := lastCell(out); ok && len(prev.fx) > 0 {
				g[0].fx, g[0].glow, g[0].hit.Index, g[0].hit.Region = prev.fx, prev.glow, prev.hit.Index, prev.hit.Region
				g[0].insetR = cw - slack
			}
		}
		cells = append(cells, g...)
	}

	gap(true)
	if len(j.Sep) > 0 {
		var sep []cell
		if n := lay.boxCells(j.SepPad.Left); n > 0 {
			sep = append(sep, lay.plainCells(strings.Repeat(" ", n), j.PadStyle, hit, false, true)...)
		}
		for _, p := range j.Sep {
			sep = append(sep, lay.textToCells(p.Text, p.Style, hit, false, true)...)
		}
		if n := lay.boxCells(j.SepPad.Right); n > 0 {
			sep = append(sep, lay.plainCells(strings.Repeat(" ", n), j.PadStyle, hit, false, true)...)
		}
		cells = append(cells, sep...)
		gap(false)
	}

	return out, cells
}

func rowsAt(cells []cell, rows, at int) [][]cell {
	grid := make([][]cell, rows)
	for i := range grid {
		if i == at {
			grid[i] = cells
		} else {
			grid[i] = blankRowLike(cells)
		}
	}
	return grid
}

// boxCells is a padding side in whole cells.
func (lay *Layout) boxCells(l module.Length) int {
	if l.Px {
		return lay.pxCells(lay.padPxPhys(l.Value))
	}
	return max(l.Value, 0)
}

func lastCell(out []run) (cell, bool) {
	for i := len(out) - 1; i >= 0; i-- {
		r := out[i]
		if len(r.grid) > 0 && len(r.grid[0]) > 0 {
			return r.grid[0][len(r.grid[0])-1], true
		}
		if len(r.cells) > 0 {
			return r.cells[len(r.cells)-1], true
		}
	}
	return cell{}, false
}

// trimTail drops n columns off the end of out, for a negative gap: the
// cells laid after overwrite these. a wide cell cut through is replaced by
// blanks for the columns that survive.
func trimTail(out []run, n int) []run {
	for n > 0 && len(out) > 0 {
		r := out[len(out)-1]
		w := r.width()
		if w <= n {
			n -= w
			out = out[:len(out)-1]
			continue
		}
		if len(r.grid) > 0 {
			g := make([][]cell, len(r.grid))
			for i, row := range r.grid {
				g[i] = trimCols(row, n)
			}
			r.grid = g
		} else {
			r.cells = trimCols(r.cells, n)
		}
		out[len(out)-1] = r
		n = 0
	}
	return out
}

func trimCols(row []cell, n int) []cell {
	keep := totalWidth(row) - n
	out := make([]cell, 0, len(row))
	w := 0
	for _, c := range row {
		cols := cellCols(c)
		if w+cols <= keep {
			out = append(out, c)
			w += cols
			continue
		}
		for ; w < keep; w++ {
			out = append(out, blankCellFrom(c))
		}
		break
	}
	return out
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func sign(v int) int {
	if v < 0 {
		return -1
	}
	return 1
}

// slotRuns is one slot's segments laid out at its current detail level.
//
// The runs are cached and handed out shared: the fitting pass only ever
// reassigns run.cells to a sub-slice or to a freshly cloned one, and
// buildBlocks copies every cell out before Render trims anything, so nothing
// downstream writes through into the cache.
func (lay *Layout) slotRuns(side, idx int, spacer bool) []run {
	lvl := lay.slotLevel(side, idx)
	levelCache := lay.slotLevels(side, idx)
	if lvl < len(levelCache) && levelCache[lvl].ok {
		return levelCache[lvl].runs
	}

	groups := lay.slotGroupsOf(side, idx)
	innerGroup := 0
	if len(groups) > 0 {
		innerGroup = groups[len(groups)-1]
	}

	segs := lay.slotSegments(side, idx)
	out := lay.positionSlot(side, idx, spacer, groups, innerGroup, segs)
	if lvl < len(levelCache) {
		levelCache[lvl] = cachedRuns{runs: out, ok: true}
	}
	return out
}

func (lay *Layout) positionSlot(side, idx int, spacer bool, groups []int, innerGroup int, segs []module.Segment) []run {
	if len(segs) == 0 {
		return nil
	}
	rows := lay.rowCount()
	if lay.px == 0 && rows == 1 {
		return lay.rowRuns(side, idx, spacer, groups, innerGroup, segs, 0, 1)
	}
	// a multiline block shares one box. adjacent items can have different insets.
	if lay.px > 0 && len(segs) > 1 {
		for _, seg := range segs {
			if t, ok := seg.Content.(module.Text); ok && strings.ContainsRune(t.S, '\n') {
				return lay.multiRowSlotRuns(side, idx, spacer, groups, innerGroup, segs, rows)
			}
		}
		var out []run
		start := 0
		for i := 1; i < len(segs); i++ {
			a, b := &segs[i-1], &segs[i]
			if a.PadTop == b.PadTop && a.PadBottom == b.PadBottom && a.BoxTop == b.BoxTop && a.BoxBottom == b.BoxBottom && a.VAlign == b.VAlign {
				continue
			}
			out = append(out, lay.multiRowSlotRuns(side, idx, spacer, groups, innerGroup, segs[start:i], rows)...)
			start = i
		}
		if start != 0 {
			return append(out, lay.multiRowSlotRuns(side, idx, spacer, groups, innerGroup, segs[start:], rows)...)
		}
	}
	return lay.multiRowSlotRuns(side, idx, spacer, groups, innerGroup, segs, rows)
}

func (lay *Layout) multiRowSlotRuns(side, idx int, spacer bool, groups []int, innerGroup int, segs []module.Segment, nrows int) []run {
	top, bottom := lay.slotVPad(segs)
	gt, gb := lay.groupVPad(groups, false)
	top += gt
	bottom += gb
	area := nrows - top - bottom
	var yTop, freePx, lineOffset int
	ch := lay.cellHPx()
	if lay.px > 0 {
		yTop, freePx = lay.textArea(segs, groups, nrows)
		top, area = yTop/ch, (max(freePx, 0)+ch-1)/ch
		lineOffset = yTop % ch
		bottom = nrows - top - area
	}
	segRows := splitSegmentRows(segs, max(area, 1))
	if len(segRows) > 1 {
		// lift module-level pixel padding off outer segments so it wraps all rows symmetrically
		var slotPadL, slotPadR int
		if len(segRows[0]) > 0 && segRows[0][0].PadLeftPx > 0 {
			slotPadL = segRows[0][0].PadLeftPx
			segRows[0][0].PadLeftPx = 0
		}
		lastRow := segRows[len(segRows)-1]
		if len(lastRow) > 0 && lastRow[len(lastRow)-1].PadRightPx > 0 {
			slotPadR = lastRow[len(lastRow)-1].PadRightPx
			lastRow[len(lastRow)-1].PadRightPx = 0
		}

		rowCells := make([][]cell, len(segRows))
		maxW := 0
		maxShrink := 0
		for r, rs := range segRows {
			lineRows := 1
			if lineOffset != 0 && top+r+1 < nrows {
				lineRows = 2
			}
			runs := lay.rowRuns(side, idx, spacer, groups, innerGroup, rs, lineOffset, lineRows)
			var flat []cell
			for _, rn := range runs {
				// a line's images move with it by whole rows
				for i := range rn.cells {
					if im := rn.cells[i].img; im != nil {
						im.padT, im.padB = lineOffset, max(0, (lineRows-1)*ch-lineOffset)
					}
				}
				flat = append(flat, rn.cells...)
				if rn.shrink > maxShrink {
					maxShrink = rn.shrink
				}
			}
			rowCells[r] = flat
			if w := totalWidth(flat); w > maxW {
				maxW = w
			}
		}
		if maxW == 0 {
			return nil
		}
		// template filler cell from first non-empty row
		var tmpl cell
		for _, rc := range rowCells {
			if len(rc) > 0 {
				tmpl = blankCellFrom(rc[0])
				break
			}
		}
		grid := make([][]cell, nrows)
		for r := range nrows {
			cr := r - top
			if cr < 0 || cr >= len(rowCells) || r >= nrows-bottom || len(rowCells[cr]) == 0 {
				grid[r] = repeatCell(tmpl, maxW)
				continue
			}
			rc := rowCells[cr]
			w := totalWidth(rc)
			if w < maxW {
				diff := maxW - w
				var padL, padR int
				switch anchor(side) {
				case middle:
					padL = diff / 2
					padR = diff - padL
				case right:
					padL = diff
				default:
					padR = diff
				}
				fillL := blankCellFrom(rc[0])
				fillR := blankCellFrom(rc[len(rc)-1])
				padded := make([]cell, 0, len(rc)+min(diff, 2))
				if padL > 0 {
					padded = append(padded, repeatCell(fillL, padL)...)
				}
				padded = append(padded, rc...)
				if padR > 0 {
					padded = append(padded, repeatCell(fillR, padR)...)
				}
				rc = padded
			}
			grid[r] = rc
		}
		if slotPadL > 0 || slotPadR > 0 {
			padLPx, padRPx := lay.padPxPhys(slotPadL), lay.padPxPhys(slotPadR)
			cw := 8
			if lay.shaper != nil {
				if w, _ := lay.shaper.CellSize(); w > 0 {
					cw = w
				}
			}
			for r := range nrows {
				if lay.px > 0 {
					if padLPx > 0 {
						c := blankCellFrom(grid[r][0])
						c.advance, c.padL = padLPx, padLPx
						grid[r] = append([]cell{c}, grid[r]...)
					}
					if padRPx > 0 {
						c := blankCellFrom(grid[r][len(grid[r])-1])
						c.advance, c.padR = padRPx, padRPx
						grid[r] = append(grid[r], c)
					}
					continue
				}
				if padLPx > 0 {
					n := (padLPx + cw - 1) / cw
					fill := blankCellFrom(grid[r][0])
					p := repeatCell(fill, n)
					p[0].insetL = max(n*cw-padLPx, 0)
					p[0].padL = padLPx
					grid[r] = append(p, grid[r]...)
				}
				if padRPx > 0 {
					n := (padRPx + cw - 1) / cw
					fill := blankCellFrom(grid[r][len(grid[r])-1])
					p := repeatCell(fill, n)
					p[len(p)-1].insetR = max(n*cw-padRPx, 0)
					p[len(p)-1].padR = padRPx
					grid[r] = append(grid[r], p...)
				}
			}
		}
		return []run{{cells: grid[0], grid: grid, shrink: maxShrink}}
	}

	// single-row content on a multi-row bar: apply valign
	va := module.VAlignAuto
	hasMultiRowScale := false
	for _, seg := range segs {
		if va == module.VAlignAuto && seg.VAlign != module.VAlignAuto {
			va = seg.VAlign
		}
		if seg.TextSize != 0 && seg.TextSize.Scale() > 1 {
			hasMultiRowScale = true
		}
	}
	if va == module.VAlignAuto {
		va = module.VAlignCenter
	}

	// valign places text inside the rows the padding leaves; with none
	// left, -1 draws it nowhere
	targetRow := top
	if area <= 0 {
		targetRow = -1
	}
	yOffPx := 0
	runRows := 1
	workSegs := segs

	if lay.px > 0 && !hasMultiRowScale && va != module.VAlignScale && freePx > 0 {
		y := yTop
		switch va {
		case module.VAlignTop:
		case module.VAlignBottom:
			y += freePx - ch
		default:
			y = (2*yTop + freePx - ch) / 2
		}
		// the baseline can enter either inset. only the outer box clips ink.
		targetRow, yOffPx = y/ch, y%ch
		if yOffPx > 0 && targetRow+1 < nrows {
			runRows = 2
		}
	} else if !hasMultiRowScale && area > 0 {
		switch va {
		case module.VAlignTop:
		case module.VAlignBottom:
			targetRow = top + area - 1
		case module.VAlignScale:
			scaleN := min(area, vaxis.MaxTextScale)
			if lay.px > 0 {
				scaleN = max(1, min(scaleN, freePx/ch))
			}
			workSegs = make([]module.Segment, len(segs))
			copy(workSegs, segs)
			for i := range workSegs {
				if _, ok := workSegs[i].Content.(module.Text); ok && workSegs[i].TextSize == 0 {
					workSegs[i].TextSize = vaxis.Scaled(scaleN, 0)
				}
			}
		default: // VAlignCenter
			if area%2 == 1 {
				targetRow = top + area/2
			} else if lay.shaper != nil {
				if _, ch := lay.shaper.CellSize(); ch > 0 {
					yOffPx = (area - 1) * ch / 2
					runRows = area
				}
			}
		}
	}

	baseRuns := lay.rowRuns(side, idx, spacer, groups, innerGroup, workSegs, yOffPx, runRows)
	if nrows == 1 && targetRow == 0 {
		return baseRuns
	}
	out := make([]run, 0, len(baseRuns))
	for _, r := range baseRuns {
		if len(r.grid) > 0 {
			out = append(out, r)
			continue
		}
		// an image spans every row and finds its own place in them
		rowOf := targetRow
		for i := range r.cells {
			if im := r.cells[i].img; im != nil {
				im.rows, im.va, rowOf = nrows, va, 0
			}
		}
		grid := rowsAt(r.cells, nrows, rowOf)
		out = append(out, run{cells: grid[0], grid: grid, shrink: r.shrink, elide: r.elide})
	}
	return out
}

func repeatCell(c cell, n int) []cell {
	if n > 0 && c.advance != 0 {
		c.advance = n
		return []cell{c}
	}
	if n <= 0 {
		return nil
	}
	out := make([]cell, n)
	for i := range n {
		out[i] = c
	}
	return out
}

func splitSegmentRows(segs []module.Segment, maxRows int) [][]module.Segment {
	rows := [][]module.Segment{{}}
	for _, seg := range segs {
		txt, ok := seg.Content.(module.Text)
		if !ok || !strings.ContainsRune(txt.S, '\n') {
			rows[len(rows)-1] = append(rows[len(rows)-1], seg)
			continue
		}
		parts := strings.Split(txt.S, "\n")
		for pi, p := range parts {
			if pi > 0 {
				if len(rows) >= maxRows {
					break
				}
				rows = append(rows, nil)
			}
			if p == "" {
				continue
			}
			sub := seg
			// the outer edges wrap the block once.
			if pi > 0 {
				sub.PadLeftPx = 0
			}
			if pi+1 < len(parts) {
				sub.PadRightPx = 0
			}
			sub.Content = module.Text{S: p, Shrink: txt.Shrink, Elide: txt.Elide}
			rows[len(rows)-1] = append(rows[len(rows)-1], sub)
		}
	}
	return rows
}

func fontStyleOf(f *module.FontSpec) text.FontStyle {
	if f == nil {
		return text.FontStyle{}
	}
	return text.FontStyle{
		Family:       f.Family,
		SizePt:       f.Size,
		Weight:       f.Weight,
		Proportional: f.Proportional,
	}
}

func isSingleIconText(s string) bool {
	return isIcon(s)
}

func sameEffects(a, b []module.Applied) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Same(b[i]) {
			return false
		}
	}
	return true
}

func canCoalesceRich(a, b module.Segment) bool {
	bt, ok := b.Content.(module.Text)
	if !ok || bt.Shrink != 0 || b.TextSize != 0 {
		return false
	}
	if a.Region != b.Region || a.Shape != b.Shape || a.Active != b.Active {
		return false
	}
	if a.Style.Background != b.Style.Background || isNeighbor(a.Style.Foreground) || isNeighbor(b.Style.Foreground) {
		return false
	}
	if a.HoverGlow != b.HoverGlow || a.Tooltip != b.Tooltip {
		return false
	}
	if a.PadRightPx != 0 || b.PadLeftPx != 0 || a.CellPadding || b.CellPadding {
		return false
	}
	if !sameEffects(a.Effects, b.Effects) {
		return false
	}
	if a.Font == nil && b.Font == nil {
		return true
	}
	if a.Font == nil || b.Font == nil {
		return false
	}
	return a.Font.Equal(b.Font)
}

func (lay *Layout) wantsRich(seg module.Segment, txt string, yOffPx int) bool {
	if lay.shaper == nil || seg.TextSize != 0 || !lay.raster.PixelLayout() {
		return false
	}
	if lay.raster == config.RasterFull || seg.PadLeftPx > 0 || seg.PadRightPx > 0 {
		return true
	}
	if seg.Font != nil && seg.Font.Active() {
		return true
	}
	if yOffPx != 0 && (lay.px > 0 || !isSingleIconText(txt)) {
		return true
	}
	return false
}

func (lay *Layout) rowRuns(side, idx int, spacer bool, groups []int, innerGroup int, segs []module.Segment, yOffPx, runRows int) []run {
	var out []run
	for i := 0; i < len(segs); {
		seg := segs[i]
		hit := Hit{Side: side, Index: idx, Region: seg.Region, Shape: seg.Shape, Group: innerGroup}
		switch c := seg.Content.(type) {
		case module.Join:
			i++
			out = lay.appendJoin(out, side, c, groups, &seg, idx)
		case module.Image:
			i++
			if c.Img == nil || c.Cells <= 0 {
				continue
			}
			ic := imageCells(c, seg.Style, hit, spacer, runRows)
			gt, gb := lay.groupVPad(groups, true)
			ic[0].img.padT = gt + lay.vPadPx(seg.PadTop) + lay.vPadPx(seg.BoxTop)
			ic[0].img.padB = gb + lay.vPadPx(seg.PadBottom) + lay.vPadPx(seg.BoxBottom)
			out = append(out, run{cells: tagCells(lay.padImageCells(ic, seg, hit, spacer), seg.Effects, seg.HoverGlow, seg.GlowWhole, groups, seg.Active, seg.Tooltip)})
		case module.Text:
			if lay.px > 0 && seg.CellPadding {
				i++
				blank := pixelBlank(len(c.S)*lay.px, seg.Style, hit, true, spacer)
				cells := lay.padPixelCells([]cell{blank}, seg, hit, spacer)
				out = append(out, run{cells: tagCells(cells, seg.Effects, seg.HoverGlow, seg.GlowWhole, groups, seg.Active, seg.Tooltip)})
				continue
			}
			if lay.wantsRich(seg, c.S, yOffPx) {
				j := i + 1
				if c.Shrink == 0 {
					for j < len(segs) && canCoalesceRich(segs[j-1], segs[j]) {
						j++
					}
				}
				spans := make([]text.StyledSpan, 0, j-i)
				for k := i; k < j; k++ {
					kt := segs[k].Content.(module.Text)
					spans = append(spans, lay.styledSpan(kt.S, segs[k].Style))
				}
				padL := lay.padPxPhys(segs[i].PadLeftPx)
				padR := lay.padPxPhys(segs[j-1].PadRightPx)
				if lay.px > 0 {
					if r := lay.shaper.ShapePixels(spans, fontStyleOf(seg.Font), padL, padR, yOffPx, runRows); r != nil {
						cells := []cell{lay.shapedPixels(r, seg.Style, hit, true, spacer)}
						out = append(out, run{cells: tagCells(cells, seg.Effects, seg.HoverGlow, seg.GlowWhole, groups, seg.Active, seg.Tooltip), shrink: c.Shrink, elide: c.Elide})
						i = j
						continue
					}
				} else if r := lay.shaper.ShapeRich(spans, fontStyleOf(seg.Font), padL, padR, yOffPx, runRows); r != nil {
					cells := runCells(r, seg.Style, hit, true, spacer)
					if len(cells) > 0 {
						il, ir := r.Insets()
						cells[0].insetL = il
						cells[0].padL = padL
						cells[len(cells)-1].insetR = ir
						cells[len(cells)-1].padR = padR
					}
					out = append(out, run{
						cells:  tagCells(cells, seg.Effects, seg.HoverGlow, seg.GlowWhole, groups, seg.Active, seg.Tooltip),
						shrink: c.Shrink,
						elide:  c.Elide,
					})
					i = j
					continue
				}
			}
			i++
			out = append(out, run{
				cells:  tagCells(lay.textSegCells(c.S, seg, hit, true, spacer, runRows), seg.Effects, seg.HoverGlow, seg.GlowWhole, groups, seg.Active, seg.Tooltip),
				shrink: c.Shrink,
				elide:  c.Elide,
			})
		default:
			i++
		}
	}
	return out
}

func tagCells(cells []cell, fx []module.Applied, glow *module.EffectSpec, glowWhole bool, groups []int, active bool, tip *module.TooltipContent) []cell {
	if len(fx) > 0 || glow != nil || len(groups) > 0 || active || tip != nil {
		for i := range cells {
			cells[i].fx = fx
			cells[i].glow = glow
			cells[i].glowWhole = glowWhole
			cells[i].groups = groups
			cells[i].active = active
			cells[i].tooltip = tip
		}
	}
	return cells
}

func (lay *Layout) isSpacer(side, idx int) bool {
	return lay.joinAt(side, idx) != nil
}

// joinAt is the join entry at a slot, nil for a module.
func (lay *Layout) joinAt(side, idx int) *config.Join {
	if idx < 0 || idx >= len(lay.joins[side]) {
		return nil
	}
	return lay.joins[side][idx]
}

// visibleSlots returns the slots of a side that take part in the layout, in
// order: everything that draws, plus spacers, which count even when empty.
//
// A slot with no segments contributes nothing, which leaves separators
// stranded: `[cpu, join: " │ ", mpris]` with no player would draw a trailing
// "cpu │ ". So a spacer is dropped when the modules on a side it faces
// exist but are all empty. Facing *nothing* is different from facing
// something empty: a trailing divider at the edge of a side faces the rest
// of the bar rather than a neighbour, and is kept.
func (lay *Layout) visibleSlots(side int) []int {
	n := len(lay.snapshots[side])
	empty := make([]bool, n)
	hidden := make([]bool, n)
	for i := range n {
		hidden[i] = lay.slotHiddenByDrawer(side, i)
		empty[i] = hidden[i] || len(lay.slotSegments(side, i)) == 0
	}

	// anyL[i] reports whether any non-spacer slot below i has output,
	// and existsL[i] whether any non-spacer slot is there at all.
	anyL, existsL := make([]bool, n+1), make([]bool, n+1)
	for i := range n {
		anyL[i+1], existsL[i+1] = anyL[i], existsL[i]
		if hidden[i] || lay.isSpacer(side, i) {
			continue
		}
		existsL[i+1] = true
		anyL[i+1] = anyL[i] || !empty[i]
	}
	anyR, existsR := make([]bool, n+1), make([]bool, n+1)
	for i := n - 1; i >= 0; i-- {
		anyR[i], existsR[i] = anyR[i+1], existsR[i+1]
		if hidden[i] || lay.isSpacer(side, i) {
			continue
		}
		existsR[i] = true
		anyR[i] = anyR[i+1] || !empty[i]
	}

	out := make([]int, 0, n)
	for i := range n {
		if hidden[i] {
			continue
		}
		if lay.isSpacer(side, i) {
			if (existsL[i] && !anyL[i]) || (existsR[i+1] && !anyR[i+1]) {
				continue
			}
			// an empty join still suppresses automatic spacing.
			out = append(out, i)
			continue
		}
		if empty[i] {
			continue
		}
		out = append(out, i)
	}
	return out
}

// imageCells reserves img.Cells blank columns for an icon segment, tagging
// the first with the image so the renderer draws it spanning those columns.
// The reserved cells share one Hit so clicks route to the segment's region.
func imageCells(img module.Image, style vaxis.Style, hit Hit, spacer bool, rows int) []cell {
	out := make([]cell, 0, img.Cells)
	blank := vaxis.Cell{Character: blankChar, Style: style}
	for i := 0; i < img.Cells; i++ {
		c := cell{c: blank, hit: hit, hasMod: true, isSpacer: spacer}
		if i == 0 {
			c.img = &imgCell{img: img.Img, style: style, key: img.Key, span: img.Cells, rows: max(rows, 1), fit: img.Fit, box: img.Box}
		}
		out = append(out, c)
	}
	return out
}

func (lay *Layout) padPxPhys(logical int) int {
	if logical <= 0 {
		return 0
	}
	f := 1.0
	if lay.scale != nil {
		f = lay.scale()
	}
	return int(math.Round(float64(logical) * f))
}

func (lay *Layout) padImageCells(cells []cell, seg module.Segment, hit Hit, spacer bool) []cell {
	if lay.px > 0 {
		cells = cells[:1]
		cells[0].advance = cells[0].img.span * lay.px
		return lay.padPixelCells(cells, seg, hit, spacer)
	}
	if seg.PadLeftPx <= 0 && seg.PadRightPx <= 0 {
		return cells
	}
	padL, padR := lay.padPxPhys(seg.PadLeftPx), lay.padPxPhys(seg.PadRightPx)
	cw := 8
	if lay.shaper != nil {
		if w, _ := lay.shaper.CellSize(); w > 0 {
			cw = w
		}
	}
	blank := func(n int) []cell {
		return lay.plainCells(strings.Repeat(" ", n), seg.Style, hit, true, spacer)
	}
	if padL > 0 {
		n := (padL + cw - 1) / cw
		p := blank(n)
		p[0].insetL = max(n*cw-padL, 0)
		p[0].padL = padL
		cells = append(p, cells...)
	}
	if padR > 0 {
		n := (padR + cw - 1) / cw
		p := blank(n)
		p[len(p)-1].insetR = max(n*cw-padR, 0)
		p[len(p)-1].padR = padR
		cells = append(cells, p...)
	}
	return cells
}

func (lay *Layout) textSegCells(s string, seg module.Segment, hit Hit, hasMod, spacer bool, runRows int) []cell {
	if lay.px > 0 && seg.TextSize != 0 {
		cells := lay.plainCellsWithSize(s, seg.Style, seg.TextSize, hit, hasMod, spacer, runRows)
		return lay.padPixelCells(cells, seg, hit, spacer)
	}
	if seg.TextSize != 0 {
		cells := lay.plainCellsWithSize(s, seg.Style, seg.TextSize, hit, hasMod, spacer, runRows)
		if seg.PadLeftPx <= 0 && seg.PadRightPx <= 0 {
			return cells
		}
		padL, padR := lay.padPxPhys(seg.PadLeftPx), lay.padPxPhys(seg.PadRightPx)
		cw := 8
		if lay.shaper != nil {
			if w, _ := lay.shaper.CellSize(); w > 0 {
				cw = w
			}
		}
		if padL > 0 {
			n := (padL + cw - 1) / cw
			p := lay.plainCells(strings.Repeat(" ", n), seg.Style, hit, hasMod, spacer)
			p[0].insetL = max(n*cw-padL, 0)
			p[0].padL = padL
			cells = append(p, cells...)
		}
		if padR > 0 {
			n := (padR + cw - 1) / cw
			p := lay.plainCells(strings.Repeat(" ", n), seg.Style, hit, hasMod, spacer)
			p[len(p)-1].insetR = max(n*cw-padR, 0)
			p[len(p)-1].padR = padR
			cells = append(cells, p...)
		}
		return cells
	}
	if seg.PadLeftPx <= 0 && seg.PadRightPx <= 0 {
		return lay.textToCellsRows(s, seg.Style, hit, hasMod, spacer, runRows)
	}
	// px padding snaps the text to whole cells; the insets keep effects exact
	padL, padR := lay.padPxPhys(seg.PadLeftPx), lay.padPxPhys(seg.PadRightPx)
	cw := lay.cellPx()
	cells := lay.textToCellsRows(s, seg.Style, hit, hasMod, spacer, runRows)
	if padL > 0 {
		n := (padL + cw - 1) / cw
		p := lay.plainCells(strings.Repeat(" ", n), seg.Style, hit, hasMod, spacer)
		p[0].insetL = max(n*cw-padL, 0)
		p[0].padL = padL
		cells = append(p, cells...)
	}
	if padR > 0 {
		n := (padR + cw - 1) / cw
		p := lay.plainCells(strings.Repeat(" ", n), seg.Style, hit, hasMod, spacer)
		p[len(p)-1].insetR = max(n*cw-padR, 0)
		p[len(p)-1].padR = padR
		cells = append(cells, p...)
	}
	return cells
}

// textToCells splits text into grapheme cells carrying hit metadata. Scripts
// a cell grid cannot hold are split off first and laid out as rasterised
// runs; everything else stays real terminal text.
func (lay *Layout) textToCells(s string, style vaxis.Style, hit Hit, hasMod, spacer bool) []cell {
	return lay.textToCellsRows(s, style, hit, hasMod, spacer, 1)
}

func (lay *Layout) textToCellsRows(s string, style vaxis.Style, hit Hit, hasMod, spacer bool, runRows int) []cell {
	if lay.raster == config.RasterOff {
		return lay.plainCellsWithSize(s, style, 0, hit, hasMod, spacer, runRows)
	}
	parts := text.Split(s)
	if parts == nil {
		return lay.plainCellsWithSize(s, style, 0, hit, hasMod, spacer, runRows)
	}
	var out []cell
	bold := style.Attribute&vaxis.AttrBold != 0
	italic := style.Attribute&vaxis.AttrItalic != 0
	for _, p := range parts {
		// The shaper comes up in the background, so until it does this
		// falls through to the terminal and repaints when it is ready.
		if p.Complex {
			if lay.px > 0 {
				sp := lay.styledSpan(p.Text, style)
				if r := lay.shaper.ShapePixels([]text.StyledSpan{sp}, text.FontStyle{}, 0, 0, 0, 1); r != nil {
					out = append(out, lay.shapedPixels(r, style, hit, hasMod, spacer))
					continue
				}
			}
			if r := lay.shaper.Shape(p.Text, bold, italic); r != nil {
				out = append(out, runCells(r, style, hit, hasMod, spacer)...)
				continue
			}
		}
		out = append(out, lay.plainCellsWithSize(p.Text, style, 0, hit, hasMod, spacer, runRows)...)
	}
	return out
}

func (lay *Layout) plainCells(s string, style vaxis.Style, hit Hit, hasMod, spacer bool) []cell {
	return lay.plainCellsWithSize(s, style, 0, hit, hasMod, spacer, 1)
}

func (lay *Layout) plainCellsWithSize(s string, style vaxis.Style, ts vaxis.TextSize, hit Hit, hasMod, spacer bool, runRows int) []cell {
	chars := lay.characters(s)
	out := make([]cell, 0, len(chars))
	for _, ch := range chars {
		if lay.raster.PixelLayout() && ts == 0 && ch.Width == 2 && lay.shaper != nil && isIcon(ch.Grapheme) {
			r, _ := utf8.DecodeRuneInString(ch.Grapheme)
			if run := lay.shaper.IconRows(r, 2, runRows); run != nil {
				if lay.px > 0 {
					c := pixelBlank(2*lay.px, style, hit, hasMod, spacer)
					c.txt = &textCell{run: run, icon: true}
					out = append(out, c)
					continue
				}
				out = append(out, runCells(run, style, hit, hasMod, spacer)...)
				continue
			}
		}
		out = append(out, cell{
			c:        vaxis.Cell{Character: ch, Style: style, Size: ts},
			hit:      hit,
			hasMod:   hasMod,
			isSpacer: spacer,
		})
	}
	if lay.px > 0 {
		for i := range out {
			if out[i].advance == 0 {
				out[i].advance = cellCols(out[i]) * lay.px
			}
		}
	}
	return out
}

// vPadPx is a vertical padding side in physical px.
func (lay *Layout) vPadPx(l module.Length) int {
	if l.Px {
		return lay.padPxPhys(l.Value)
	}
	return max(l.Value, 0) * lay.cellHPx()
}

// vPadRows is a vertical padding side in whole rows, px rounding up.
func (lay *Layout) vPadRows(l module.Length) int {
	if !l.Px {
		return max(l.Value, 0)
	}
	px := lay.padPxPhys(l.Value)
	if px <= 0 {
		return 0
	}
	ch := lay.cellHPx()
	return (px + ch - 1) / ch
}

func (lay *Layout) groupVPad(groups []int, pixels bool) (top, bottom int) {
	measure := lay.vPadRows
	if pixels {
		measure = lay.vPadPx
	}
	for _, id := range groups {
		if g := lay.groupByID[id]; g != nil {
			top += measure(g.Padding.Top)
			bottom += measure(g.Padding.Bottom)
		}
	}
	return
}

// slotVPad is the rows a slot's vertical padding takes off the top and
// bottom, the widest any of its segments asks for.
func (lay *Layout) slotVPad(segs []module.Segment) (top, bottom int) {
	for _, s := range segs {
		top = max(top, lay.vPadRows(s.PadTop)+lay.vPadRows(s.BoxTop))
		bottom = max(bottom, lay.vPadRows(s.PadBottom)+lay.vPadRows(s.BoxBottom))
	}
	return top, bottom
}

// cellHPx is one cell's height in physical px, 16 until the shaper knows.
func (lay *Layout) cellHPx() int {
	if lay.shaper != nil {
		if _, h := lay.shaper.CellSize(); h > 0 {
			return h
		}
	}
	return 16
}

// cellPx is one cell's width in physical px, 8 until the shaper knows.
func (lay *Layout) cellPx() int {
	if lay.shaper != nil {
		if w, _ := lay.shaper.CellSize(); w > 0 {
			return w
		}
	}
	return 8
}

// pxCells is how many whole cells px physical pixels round up to.
func (lay *Layout) pxCells(px int) int {
	if px <= 0 {
		return 0
	}
	cw := lay.cellPx()
	return (px + cw - 1) / cw
}

// SegmentsWidth measures rendered segments in bar columns.
func (lay *Layout) SegmentsWidth(segs []module.Segment) int {
	runs := lay.positionSlot(0, 0, false, nil, 0, segs)
	unit := max(1, lay.px)
	return (runsWidth(runs) + unit - 1) / unit
}

// characters splits s into graphemes with the widths the bar draws them at.
func (lay *Layout) characters(s string) []vaxis.Character {
	chars := vaxis.Characters(s)
	for i := range chars {
		switch {
		case isIcon(chars[i].Grapheme):
			chars[i].Width = 2
		case lay.term != nil:
			chars[i].Width = lay.term.CharacterWidth(chars[i].Grapheme)
		}
	}
	return chars
}

// isIcon is a lone private use codepoint, which is where nerd font icons
// live, minus the ranges kitty draws itself at one cell (powerline, fira
// code progress, branch drawing).
func isIcon(g string) bool {
	r, n := utf8.DecodeRuneInString(g)
	if n != len(g) {
		return false
	}
	switch {
	case r >= 0xe0b0 && r <= 0xe0bf, r >= 0xe0d6 && r <= 0xe0d7,
		r >= 0xee00 && r <= 0xee0b, r >= 0xf5d0 && r <= 0xf60d:
		return false
	}
	return r >= 0xe000 && r <= 0xf8ff || r >= 0xf0000 && r <= 0xffffd || r >= 0x100000 && r <= 0x10fffd
}

func cellCols(c cell) int {
	if c.advance != 0 {
		return c.advance
	}
	return cellColsNative(c)
}

func cellColsNative(c cell) int {
	if c.c.Size != 0 {
		cols, _ := c.c.Size.Cells(max(c.c.Width, 1))
		return max(cols, 1)
	}
	return c.c.Width
}

func cellRows(c cell) int {
	if c.c.Size != 0 {
		_, rows := c.c.Size.Cells(max(c.c.Width, 1))
		return max(rows, 1)
	}
	return 1
}

// placeCell puts one cell in the bar row at (row, x), padding wide or multicell
// graphemes across the cells they cover so hit/effect tables answer for all of them.
// Returns x + claimed column width.
func (lay *Layout) placeCell(row, x int, c cell) int {
	cols := cellCols(c)
	if cols == 0 {
		// Layout budgeted no column for this, but vaxis spends one on any
		// cell it holds. Drop it instead of letting it push the row over.
		return x
	}
	if x+cols > lay.width {
		return x + cols
	}
	if row < 0 || row >= len(lay.state) {
		return x + cols
	}
	if c.c.Size != 0 {
		rows := cellRows(c)
		if row+rows > len(lay.state) {
			// multicell doesn't fit vertically; fall back to normal cell
			c.c.Size = 0
			cols = c.c.Width
			if cols <= 0 || x+cols > lay.width {
				return x + max(cols, 0)
			}
		} else {
			lay.state[row][x] = c
			for dy := 0; dy < rows; dy++ {
				for dx := 0; dx < cols; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					cont := cell{
						c:        vaxis.Cell{Style: c.c.Style},
						hit:      c.hit,
						hasMod:   c.hasMod,
						isSpacer: c.isSpacer,
						fx:       c.fx,
						glow:     c.glow,
						groups:   c.groups,
						active:   c.active,
						tooltip:  c.tooltip,
						mcCont:   true,
					}
					if dx == cols-1 {
						cont.insetR = c.insetR
						cont.padR = c.padR
					}
					lay.state[row+dy][x+dx] = cont
				}
			}
			return x + cols
		}
	}
	if !lay.state[row][x].mcCont {
		lay.state[row][x] = c
	}
	for w := 1; w < cols; w++ {
		if !lay.state[row][x+w].mcCont {
			empty := vaxis.Cell{Style: c.c.Style}
			lay.state[row][x+w] = cell{c: empty, hit: c.hit, hasMod: c.hasMod, isSpacer: c.isSpacer, gap: c.gap, jpos: c.jpos + w, jw: c.jw, jhit: c.jhit, fx: c.fx, glow: c.glow, glowWhole: c.glowWhole, groups: c.groups, active: c.active, tooltip: c.tooltip}
		}
	}
	return x + cols
}

func totalWidth(cells []cell) int {
	w := 0
	for _, c := range cells {
		w += cellCols(c)
	}
	return w
}

// trimStart keeps the leading cells that fit in w, optionally appending an
// ellipsis.
func (lay *Layout) trimStart(cells []cell, w int, ellipsis bool) []cell {
	if w <= 0 {
		return nil
	}
	if occupiedWidth(cells) <= w {
		return cells
	}
	if lay.px > 0 {
		return lay.trimPixels(cells, w, ellipsis, false)
	}
	if ellipsis {
		if lay.ellipsisWidth >= w {
			return nil
		}
		w -= lay.ellipsisWidth
	}
	acc := 0
	end := 0
	for ; end < len(cells) && acc+cellCols(cells[end]) <= w; end++ {
		acc += cellCols(cells[end])
	}
	if ellipsis {
		for end > 0 && acc+lay.ellipsisCols(cells[end-1]) > w+lay.ellipsisWidth {
			end--
			acc -= cellCols(cells[end])
		}
	}
	trim := cells[:end]
	if ellipsis {
		trim = lay.withEllipsisAfter(trim)
	}
	return trim
}

// trims one row to w columns and pads any short remainder so multi-row strips stay rectangular.
func (lay *Layout) trimRowToWidth(cells []cell, w int, ellipsis bool, elide module.Elide) []cell {
	if w <= 0 {
		return nil
	}
	var trim []cell
	switch elide {
	case module.ElideStart:
		trim = lay.trimEnd(cells, w, ellipsis)
	case module.ElideMiddle:
		trim = lay.trimMiddle(cells, w, ellipsis)
	default:
		trim = lay.trimStart(cells, w, ellipsis)
	}
	tw := totalWidth(trim)
	if tw < w {
		var fill cell
		if len(trim) > 0 {
			fill = blankCellFrom(trim[len(trim)-1])
		} else if len(cells) > 0 {
			fill = blankCellFrom(cells[0])
		} else {
			fill = cell{c: vaxis.Cell{Character: blankChar}}
		}
		out := clone(trim)
		out = append(out, repeatCell(fill, w-tw)...)
		return out
	}
	return trim
}

// trimEnd keeps the trailing cells that fit in w, optionally prepending an
// ellipsis.
func (lay *Layout) trimEnd(cells []cell, w int, ellipsis bool) []cell {
	if w <= 0 {
		return nil
	}
	if occupiedWidth(cells) <= w {
		return cells
	}
	if lay.px > 0 {
		return lay.trimPixels(cells, w, ellipsis, true)
	}
	if ellipsis {
		if lay.ellipsisWidth >= w {
			return nil
		}
		w -= lay.ellipsisWidth
	}
	acc := 0
	start := len(cells)
	for start > 0 && acc+cellCols(cells[start-1]) <= w {
		start--
		acc += cellCols(cells[start])
	}
	if ellipsis {
		for start < len(cells) && acc+lay.ellipsisCols(cells[start]) > w+lay.ellipsisWidth {
			acc -= cellCols(cells[start])
			start++
		}
	}
	trim := cells[start:]
	if ellipsis {
		trim = lay.withEllipsisBefore(trim)
	}
	return trim
}

// trimMiddle keeps both ends of cells in w columns, the head getting the
// odd column, with the ellipsis between them. a shaped run is one image
// with nowhere to put a hole, so it falls back to cutting the tail.
func (lay *Layout) trimMiddle(cells []cell, w int, ellipsis bool) []cell {
	if w <= 0 {
		return nil
	}
	if occupiedWidth(cells) <= w {
		return cells
	}
	for _, c := range cells {
		if c.txt != nil {
			return lay.trimStart(cells, w, ellipsis)
		}
	}
	if ellipsis {
		if lay.ellipsisWidth >= w {
			return nil
		}
		w -= lay.ellipsisWidth
	}
	headW := (w + 1) / 2
	acc, end := 0, 0
	for ; end < len(cells) && acc+cellCols(cells[end]) <= headW; end++ {
		acc += cellCols(cells[end])
	}
	if ellipsis {
		w += lay.ellipsisWidth
		for end > 0 && acc+lay.ellipsisCols(cells[end-1]) > w {
			end--
			acc -= cellCols(cells[end])
		}
		if end > 0 {
			w -= lay.ellipsisCols(cells[end-1])
		} else {
			w -= lay.ellipsisWidth
		}
	}
	tailW := w - acc
	acc = 0
	start := len(cells)
	for start > end && acc+cellCols(cells[start-1]) <= tailW {
		start--
		acc += cellCols(cells[start])
	}
	out := clone(cells[:end])
	if ellipsis {
		if len(out) > 0 {
			out = append(out, lay.plainEllipsisFor(out[len(out)-1])...)
		} else {
			out = append(out, lay.ellipsisCells...)
		}
	}
	return append(out, cells[start:]...)
}

func clone(src []cell) []cell {
	out := make([]cell, len(src))
	copy(out, src)
	return out
}
