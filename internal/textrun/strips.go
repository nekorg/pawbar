package textrun

import (
	"encoding/binary"
	"image"
	"image/color"

	"golang.org/x/image/math/fixed"
)

type stripGlyph struct {
	glyphMask
	fg color.NRGBA
}

// split ink after shaping. overhangs participate on both sides of a seam.
func (r *Run) Strips(width int, prev *Run) []*image.NRGBA {
	if !r.rich || r.neighbor || len(r.chunks) == 0 || r.cuts[0] != 0 {
		return nil
	}
	s := r.s
	step := 2 * s.cellW
	if step <= 0 || width <= 2*step {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	left, right := r.reusableEdges(prev, width, step)
	if left+right < width/2 || left+right >= width {
		return nil
	}
	if s.strips == nil {
		s.strips = make(map[string]*richCached)
	}
	height := s.cellH * r.Rows()
	edges := [4]int{0, left, width - right, width}

	glyphs := s.stripScratch[:0]
	s.stripScratch = nil
	s.walkRich(r.chunks, r.runes, r.runeColor, r.originX+r.shift, r.em, r.baseline, r.squeeze, func(g glyphMask, fg color.NRGBA) {
		ink := g.mask.Bounds().Add(g.offset).Intersect(image.Rect(0, 0, width, height))
		if ink.Empty() || fg.A == 0 {
			return
		}
		glyphs = append(glyphs, stripGlyph{g, fg})
	})
	strips := make([]*image.NRGBA, 0, 3)
	buf := s.keyScratch[:0]
	for i := range 3 {
		x := edges[i]
		w := edges[i+1] - x
		if w <= 0 {
			continue
		}

		buf = binary.LittleEndian.AppendUint32(buf[:0], uint32(w))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(height))
		for _, g := range glyphs {
			if g.offset.X >= x+w || g.offset.X+g.mask.Rect.Dx() <= x {
				continue
			}
			buf = binary.LittleEndian.AppendUint64(buf, g.id)
			buf = binary.LittleEndian.AppendUint32(buf, uint32(g.offset.X-x))
			buf = binary.LittleEndian.AppendUint32(buf, uint32(g.offset.Y))
			buf = append(buf, g.fg.R, g.fg.G, g.fg.B, g.fg.A)
		}
		if c, ok := s.strips[string(buf)]; ok {
			s.tick++
			c.last = s.tick
			strips = append(strips, c.img)
			continue
		}
		out := image.NewNRGBA(image.Rect(0, 0, w, height))
		for _, g := range glyphs {
			blitColor(out, g.mask, g.offset.Sub(image.Pt(x, 0)), g.fg)
		}
		s.cachePixels(s.strips, &s.stripBytes, stripBudget, string(buf), out)
		strips = append(strips, out)
	}

	clear(glyphs)
	if cap(glyphs) <= 256 {
		s.stripScratch = glyphs[:0]
	}
	if cap(buf) <= 8192 {
		s.keyScratch = buf[:0]
	}
	return strips
}

// approximate the changed band from cluster advances. only the exact
// ordered masks, positions and colors determine whether ink is reusable.
func (r *Run) reusableEdges(prev *Run, width, step int) (int, int) {
	if prev == nil || prev == r || prev.s != r.s || len(prev.runes) != len(r.runes) || !prev.rich {
		return 0, 0
	}
	lo, hi := len(r.runes), 0
	for i, ch := range r.runes {
		if ch != prev.runes[i] || r.runeColor[i] != prev.runeColor[i] || r.runeAspect[i] != prev.runeAspect[i] {
			lo = min(lo, i)
			hi = i + 1
		}
	}
	if hi == 0 || hi-lo > len(r.runes)/2 {
		return 0, 0
	}
	var l, h fixed.Int26_6
	for i, a := range r.adv {
		if r.cuts[i+1] <= lo {
			l += a
		}
		if r.cuts[i] < hi {
			h += a
		}
	}
	origin := r.originX + r.shift
	return max(0, origin+l.Floor()) / step * step, max(0, width-origin-h.Ceil()) / step * step
}
