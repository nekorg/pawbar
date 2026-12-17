// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package textrun

import (
	"image"
	"image/color"
	"math"

	"github.com/nekorg/pawbar/internal/fontlib"
	"golang.org/x/image/math/fixed"
)

// mask rasterises a line into an 8 bit coverage mask the width of cells
// columns. A mask rather than a bitmap for three reasons: kitty wants
// straight alpha and Go's RGBA is premultiplied, recolouring a mask is a
// memcpy so a theme change costs nothing, and coverage is the only thing
// worth caching since it is what the colour is applied to.
//
// Each glyph is rendered on its own and composited over the mask, since
// Devanagari marks overlap their bases.
func (s *fontset) mask(l line, cells, originX int) *image.Alpha {
	m := image.NewAlpha(image.Rect(0, 0, cells*s.cellW, s.cellH))
	x := float64(originX)
	y := float64(s.met.baseline)
	for _, out := range l {
		for _, g := range out.Glyphs {
			if glyph, ok := s.glyphAt(out.Face, g.GlyphID, s.met.em, x+fx(g.XOffset), y-fx(g.YOffset)); ok {
				blitAlpha(m, glyph.mask, glyph.offset)
			}
			x += fx(g.XAdvance)
		}
	}
	return m
}

// iconMask rasterizes one glyph centered by its ink inside a cells*cellW by
// rows*cellH box, shrunk to fit if it has to be.
func (s *fontset) iconMask(face *fontlib.Face, gid uint32, cells, rows int) *image.Alpha {
	rows = max(rows, 1)
	w, h := cells*s.cellW, rows*s.cellH
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	x0, y0, x1, y1, ok := face.Extents(gid)
	if !ok {
		return m
	}
	scale := s.met.em / float64(face.Upem())
	inkW := float64(x1-x0) * scale
	inkH := float64(y1-y0) * scale
	if maxW := float64(w - 2); maxW > 0 && inkW > maxW {
		scale *= maxW / inkW
		inkH = float64(y1-y0) * scale
	}
	// keep single-row icon sizing even when vertically centered across rows
	if maxH := float64(s.cellH - 2); maxH > 0 && inkH > maxH {
		scale *= maxH / inkH
	}
	penX := float64(w)*0.5 - 0.5*float64(x0+x1)*scale
	penY := float64(h)*0.5 + 0.5*float64(y0+y1)*scale
	if glyph, ok := s.glyphAt(face, gid, scale*float64(face.Upem()), penX, penY); ok {
		blitAlpha(m, glyph.mask, glyph.offset)
	}
	return m
}

// glyphAt renders gid with its pen at x, y (y down) and says where the
// coverage's top left lands.
func (s *fontset) glyphAt(face *fontlib.Face, gid uint32, em, x, y float64) (glyphMask, bool) {
	px, py := math.Floor(x), math.Floor(y)
	dx, dy := x-px, y-py
	key := glyphKey{face, gid, em, dx, dy}
	base := image.Pt(int(px), int(py))
	g, ok := s.glyphs.entries[key]
	if !ok {
		cov, left, top, ok := face.Render(gid, em, dx, dy)
		if !ok || cov == nil {
			return glyphMask{}, false
		}
		s.glyphs.next++
		g = glyphMask{id: s.glyphs.next, mask: cov, offset: image.Pt(left, -top)}
		s.glyphs.put(key, g)
	}
	g.offset = g.offset.Add(base)
	return g, true
}

// blitAlpha composites cov over dst at at.
func blitAlpha(dst, cov *image.Alpha, at image.Point) {
	r := cov.Bounds().Add(at).Intersect(dst.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := cov.Pix[(y-at.Y)*cov.Stride+(r.Min.X-at.X):]
		row := dst.Pix[y*dst.Stride+r.Min.X : y*dst.Stride+r.Max.X]
		for x, d := range row {
			a := uint32(src[x])
			if a == 0 {
				continue
			}
			row[x] = uint8(a + uint32(d)*(255-a)/255)
		}
	}
}

// colourise expands a coverage mask into the straight rgba kitty's f=32
// wants, over a transparent ground so the cell's own background, and the
// panel's transparency with it, show through untouched.
//
// No gamma curve: kitty's text_composition_strategy on linux is gamma 1.0 and
// contrast 0, which is plain alpha blending. Inventing a curve here is what
// would make the ink look pasted in.
func colourise(m *image.Alpha, fg color.NRGBA) *image.NRGBA {
	b := m.Bounds()
	out := image.NewNRGBA(b)
	for y := 0; y < b.Dy(); y++ {
		src := m.Pix[y*m.Stride : y*m.Stride+b.Dx()]
		dst := out.Pix[y*out.Stride:]
		for x, a := range src {
			if a == 0 {
				continue
			}
			i := x * 4
			dst[i+0] = fg.R
			dst[i+1] = fg.G
			dst[i+2] = fg.B
			dst[i+3] = uint8(uint32(a) * uint32(fg.A) / 255)
		}
	}
	return out
}

// blitColor composites cov in fg over straight-alpha dst at at.
func blitColor(dst *image.NRGBA, cov *image.Alpha, at image.Point, fg color.NRGBA) {
	if fg.A == 0 {
		return
	}
	r := cov.Bounds().Add(at).Intersect(dst.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		srcRow := cov.Pix[(y-at.Y)*cov.Stride+(r.Min.X-at.X):]
		dstOff := y*dst.Stride + r.Min.X*4
		for col := 0; col < r.Dx(); col++ {
			a := srcRow[col]
			if a == 0 {
				continue
			}
			sa := uint32(a) * uint32(fg.A) / 255
			if sa == 0 {
				continue
			}
			i := dstOff + col*4
			da := uint32(dst.Pix[i+3])
			if da == 0 {
				dst.Pix[i+0] = fg.R
				dst.Pix[i+1] = fg.G
				dst.Pix[i+2] = fg.B
				dst.Pix[i+3] = uint8(sa)
				continue
			}
			invSa := 255 - sa
			outA := sa + da*invSa/255
			if outA == 0 {
				continue
			}
			dst.Pix[i+0] = uint8((uint32(fg.R)*sa + uint32(dst.Pix[i+0])*da*invSa/255) / outA)
			dst.Pix[i+1] = uint8((uint32(fg.G)*sa + uint32(dst.Pix[i+1])*da*invSa/255) / outA)
			dst.Pix[i+2] = uint8((uint32(fg.B)*sa + uint32(dst.Pix[i+2])*da*invSa/255) / outA)
			dst.Pix[i+3] = uint8(outA)
		}
	}
}

func fx(i fixed.Int26_6) float64 { return float64(i) / 64 }

func fixedToFloat(i fixed.Int26_6) float32 { return float32(i) / 64 }
