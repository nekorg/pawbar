package tui

import (
	"math"
	"slices"

	"github.com/nekorg/pawbar/internal/textrun"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

// grid frames count columns. pixel frames count device pixels throughout fitting.
func (lay *Layout) extent() int { return lay.width * max(1, lay.px) }

func (lay *Layout) coordScale(cw int) int {
	if lay.px > 0 {
		return 1
	}
	return cw
}

func (c cell) interval(i int) (int, int) {
	if c.advance > 0 {
		return c.x, c.x + c.advance
	}
	return i, i + 1
}

func extend(lo, hi, i int, c cell) (int, int) {
	x, end := c.interval(i)
	if lo < 0 || x < lo {
		lo = x
	}
	return lo, max(hi, end)
}

func (lay *Layout) effectCols(x, end int) (int, int, int, int) {
	cw := lay.px
	a, b := x/cw, (end+cw-1)/cw
	return a, b, x - a*cw, b*cw - end
}

func (lay *Layout) pixelIndex(x, row int) int {
	if row < 0 || row >= len(lay.state) || x < 0 || x >= lay.extent() {
		return -1
	}
	line := lay.state[row]
	for i := len(line) - 1; i >= 0; i-- {
		c := &line[i]
		if c.x <= x && x < c.x+c.advance {
			return i
		}
	}
	return -1
}

func (lay *Layout) pixelTarget(x, row int) (cell, bool) {
	return lay.targetAtIndex(lay.pixelIndex(x, row), x, row)
}

func (lay *Layout) targetAtIndex(i, x, row int) (cell, bool) {
	if i < 0 {
		return cell{}, false
	}
	line := lay.state[row]
	c := line[i]
	if !c.gap || c.jw <= 0 {
		return c, true
	}
	pos := c.jpos + x - c.x
	claim := int(math.Round(float64(c.jw) * c.jhit))
	step := 0
	if 2*pos < claim {
		step = -1
	} else if 2*pos >= 2*c.jw-claim {
		step = 1
	}
	if step != 0 {
		for j := i + step; j >= 0 && j < len(line); j += step {
			n := line[j]
			if n.hit.Side != c.hit.Side {
				break
			}
			if n.gap {
				continue
			}
			if n.hasMod {
				return n, true
			}
			break
		}
	}
	return c, true
}

// mouse, wheel and tooltip lookup share the same physical pointer position.
func (lay *Layout) HitAtPixel(x, row, cw int) (Hit, bool, int) {
	if x < 0 || cw <= 0 {
		return Hit{}, false, 0
	}
	if lay.px == 0 {
		hit, ok := lay.HitAtRow(x/cw, row, x%cw*2 < cw)
		return hit, ok, lay.GroupAtRow(x/cw, row)
	}
	i := lay.pixelIndex(x, row)
	if i < 0 {
		return Hit{}, false, 0
	}
	c, ok := lay.targetAtIndex(i, x, row)
	return c.hit, ok && c.hasMod, lay.state[row][i].hit.Group
}

func (lay *Layout) TooltipAtPixel(x, row, cw int) (*module.TooltipContent, int, int, bool) {
	if x < 0 || cw <= 0 {
		return nil, 0, 0, false
	}
	if lay.px == 0 {
		return lay.TooltipAtRow(x/cw, row, x%cw*2 < cw, cw)
	}
	c, ok := lay.pixelTarget(x, row)
	return lay.tooltipBounds(c, ok, x, cw)
}

func (lay *Layout) sampleX(col int, left bool) int {
	offset := lay.px / 4
	if !left {
		offset = lay.px - 1 - offset
	}
	return col*lay.px + offset
}

func pixelBox(b module.Box) bool {
	return b.Left.Px || b.Right.Px || b.Top.Px || b.Bottom.Px
}

func pixelJoin(j module.Join) bool {
	return j.Gap.Px || j.Gap.Value < 0 || pixelBox(j.SepPad)
}

func (lay *Layout) needsPixels() bool {
	if pixelJoin(lay.sideJoin) {
		return true
	}
	for _, g := range lay.groups {
		if g != nil && (pixelBox(g.Padding) || pixelJoin(g.Join)) {
			return true
		}
	}
	for side, slots := range lay.snapshots {
		for _, j := range lay.joins[side] {
			if j != nil && pixelJoin(*j) {
				return true
			}
		}
		for _, levels := range slots {
			for _, segs := range levels {
				for i := range segs {
					s := &segs[i]
					if s.PadLeftPx > 0 || s.PadRightPx > 0 || s.PadTop.Px || s.PadBottom.Px || s.BoxTop.Px || s.BoxBottom.Px {
						return true
					}
					if j, ok := s.Content.(module.Join); ok && pixelJoin(j) {
						return true
					}
				}
			}
		}
	}
	return false
}

// a font load, reload or scale change can switch the units of cached runs.
func (lay *Layout) prepareGeometry() {
	cw, ch := lay.shaper.CellSize()
	px := 0
	if cw > 0 && ch > 0 && lay.raster.PixelLayout() && lay.needsPixels() && lay.shaper.Ready() {
		px = cw
	}
	if px == lay.px {
		return
	}
	lay.px = px
	lay.allocState()
	lay.Invalidate()
	lay.ellipsisCells = lay.textToCells(lay.ellipsisText, vaxis.Style{}, Hit{}, false, false)
	lay.ellipsisWidth = totalWidth(lay.ellipsisCells)
}

func pixelBlank(w int, st vaxis.Style, hit Hit, mod, spacer bool) cell {
	return cell{c: vaxis.Cell{Character: blankChar, Style: st}, hit: hit, hasMod: mod, isSpacer: spacer, advance: w}
}

func (lay *Layout) length(l module.Length) int {
	if l.Px {
		return lay.padPxPhys(abs(l.Value)) * sign(l.Value)
	}
	return l.Value * lay.px
}

func (lay *Layout) pixelJoinCells(j module.Join, hit Hit, off, rows int) []cell {
	var cells []cell
	gap := lay.length(j.Gap)
	add := func(w int, st vaxis.Style) {
		if w != 0 {
			cells = append(cells, pixelBlank(w, st, hit, false, true))
		}
	}
	add(gap, j.GapStyle)
	if len(j.Sep) > 0 {
		add(lay.length(j.SepPad.Left), j.PadStyle)
		for _, piece := range j.Sep {
			if off != 0 {
				span := lay.styledSpan(piece.Text, piece.Style)
				if r := lay.shaper.ShapePixels([]textrun.StyledSpan{span}, textrun.FontStyle{}, 0, 0, off, rows); r != nil {
					cells = append(cells, lay.shapedPixels(r, piece.Style, hit, false, true))
					continue
				}
			}
			cells = append(cells, lay.textToCells(piece.Text, piece.Style, hit, false, true)...)
		}
		add(lay.length(j.SepPad.Right), j.PadStyle)
		add(gap, j.GapStyle)
	}
	return cells
}

func (lay *Layout) padPixelCells(cells []cell, seg module.Segment, hit Hit, spacer bool) []cell {
	left, right := lay.padPxPhys(seg.PadLeftPx), lay.padPxPhys(seg.PadRightPx)
	if left > 0 {
		c := pixelBlank(left, seg.Style, hit, true, spacer)
		c.padL = left
		cells = append([]cell{c}, cells...)
	}
	if right > 0 {
		c := pixelBlank(right, seg.Style, hit, true, spacer)
		c.padR = right
		cells = append(cells, c)
	}
	return cells
}

func (lay *Layout) shapedPixels(r *textrun.Run, style vaxis.Style, hit Hit, mod, spacer bool) cell {
	c := pixelBlank(r.PixelWidth(), style, hit, mod, spacer)
	c.txt = &textCell{run: r}
	c.padL, c.padR = r.PadPx()
	return c
}

// negative gaps move the pen back without reducing the painted extent.
func occupiedWidth(line []cell) int {
	_, end := advanceLine(line, 0, 0)
	return end
}

func advanceLine(line []cell, x, end int) (int, int) {
	for _, c := range line {
		x = max(0, x+cellCols(c))
		end = max(end, x)
	}
	return x, end
}

// cut the final run in pixels. the shaper picks the surviving clusters.
func (lay *Layout) trimPixels(line []cell, width int, ellipsis, fromRight bool) []cell {
	i, step := 0, 1
	if fromRight {
		i, step = len(line)-1, -1
	}
	budget := width
	if ellipsis && lay.ellipsisWidth > 0 && width < lay.ellipsisWidth {
		return nil
	}
	embedded := false
	var out []cell
	for ; i >= 0 && i < len(line) && width > 0; i += step {
		c := line[i]
		if c.advance <= width {
			out = append(out, c)
			width = min(budget, width-c.advance)
			continue
		}
		if c.txt != nil && !c.txt.icon {
			if ellipsis && width < c.txt.run.EllipsisWidth() {
				break
			}
			embedded = ellipsis
			t := *c.txt
			t.cutLeft = t.cutLeft || fromRight
			t.cutRight = t.cutRight || !fromRight
			t.ellipsis = ellipsis
			c.txt = &t
			c.advance = width
			out = append(out, c)
		} else if c.img == nil && c.txt == nil && c.c.Character == blankChar {
			c.advance = width
			out = append(out, c)
		}
		break
	}
	if ellipsis && !embedded && lay.ellipsisWidth > 0 {
		// a cut in a gap or a sliver of a label needs room for a whole ellipsis.
		trimmed := lay.trimPixels(line, budget-lay.ellipsisWidth, false, fromRight)
		if fromRight {
			return lay.withEllipsisBefore(trimmed)
		}
		return lay.withEllipsisAfter(trimmed)
	}
	if fromRight {
		slices.Reverse(out)
	}
	return out
}

func (lay *Layout) textArea(segs []module.Segment, groups []int, rows int) (int, int) {
	top, bottom := 0, 0
	for _, s := range segs {
		if rows == 1 && !s.PadTop.Px && !s.PadBottom.Px && !s.BoxTop.Px && !s.BoxBottom.Px {
			continue
		}
		top = max(top, lay.vPadPx(s.PadTop)+lay.vPadPx(s.BoxTop))
		bottom = max(bottom, lay.vPadPx(s.PadBottom)+lay.vPadPx(s.BoxBottom))
	}
	gt, gb := lay.groupVPad(groups, true)
	top += gt
	bottom += gb
	return top, rows*lay.cellHPx() - top - bottom
}

func (lay *Layout) styledSpan(text string, st vaxis.Style) textrun.StyledSpan {
	s := textrun.StyledSpan{Text: text, Bold: st.Attribute&vaxis.AttrBold != 0, Italic: st.Attribute&vaxis.AttrItalic != 0}
	if lay.px > 0 && isNeighbor(st.Foreground) {
		s.Neighbor = true
	} else {
		s.Fg = lay.fgOf(st)
	}
	return s
}
