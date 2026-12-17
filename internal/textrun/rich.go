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
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nekorg/pawbar/internal/fontlib"
	"golang.org/x/image/math/fixed"
)

// font style for proportional or custom-family shaping.
type FontStyle struct {
	Family       string
	SizePt       float64
	Weight       int
	Proportional bool
}

// one styled text span inside a single-pass multi-color run.
type StyledSpan struct {
	Text     string
	Fg       color.NRGBA
	Bold     bool
	Italic   bool
	Neighbor bool
}

type richCached struct {
	img  *image.NRGBA
	last uint64
}

type richChunk struct {
	start int
	line  line
}

// shapes multi-color styled spans continuously along one subpixel pen.
func (sh *Shaper) ShapeRich(spans []StyledSpan, fs FontStyle, padL, padR, yOffPx, rows int) *Run {
	return sh.shapeRich(spans, fs, padL, padR, yOffPx, rows, false)
}

// keeps the measured advance and leaves the last column's spare pixels free.
func (sh *Shaper) ShapePixels(spans []StyledSpan, fs FontStyle, padL, padR, yOffPx, rows int) *Run {
	return sh.shapeRich(spans, fs, padL, padR, yOffPx, rows, true)
}

func (sh *Shaper) shapeRich(spans []StyledSpan, fs FontStyle, padL, padR, yOffPx, rows int, exact bool) *Run {
	if sh == nil || len(spans) == 0 {
		return nil
	}
	s, ok := sh.ready()
	if !ok {
		return nil
	}
	padL = max(padL, 0)
	padR = max(padR, 0)
	rows = max(rows, 1)

	key := richRunKey(spans, fs, padL, padR, yOffPx, rows)
	if exact {
		key = "pixels\x00" + key
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.richRuns[key]; ok {
		r.used = true
		return r
	}
	r := s.measureRich(key, spans, fs, padL, padR, yOffPx, rows, exact)
	if r == nil {
		return nil
	}
	r.used = true
	sweep(s.richRuns, 64, func(v *Run) *bool { return &v.used })
	s.richRuns[key] = r
	return r
}

func richRunKey(spans []StyledSpan, fs FontStyle, padL, padR, yOffPx, rows int) string {
	var b strings.Builder
	b.WriteString(fs.Family)
	b.WriteByte(0)
	b.WriteString(strconv.FormatFloat(fs.SizePt, 'f', 2, 64))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(fs.Weight))
	b.WriteByte(':')
	b.WriteString(boolKey(fs.Proportional))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(padL))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(padR))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(yOffPx))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(rows))
	for _, sp := range spans {
		b.WriteByte(1)
		b.WriteString(sp.Text)
		b.WriteByte(2)
		b.WriteString(strconv.Itoa(int(sp.Fg.R)))
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(int(sp.Fg.G)))
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(int(sp.Fg.B)))
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(int(sp.Fg.A)))
		b.WriteByte(',')
		b.WriteString(boolKey(sp.Bold))
		b.WriteString(boolKey(sp.Italic))
		b.WriteString(boolKey(sp.Neighbor))
	}
	return b.String()
}

func (s *fontset) familiesForFont(text string, fs FontStyle) []string {
	var out []string
	seen := map[string]bool{}
	add := func(fam string) {
		if fam == "" || seen[fam] {
			return
		}
		seen[fam] = true
		out = append(out, fam)
	}

	if fs.Family != "" {
		add(fs.Family)
	} else if fs.Proportional {
		add(familySans)
	}
	add(termFamily)
	add(s.met.family)
	if s.met.symbolsPath != "" {
		add(symbolsFamily)
	}
	add("Symbols Nerd Font Mono")
	add("Symbols Nerd Font")

	for _, r := range text {
		if fam := s.met.familyFor(r); fam != "" {
			add(fam)
		}
		if !isHostile(r) {
			continue
		}
		for _, sf := range scriptFamilies {
			if unicode.Is(sf.tbl, r) {
				for _, fam := range sf.fams {
					add(fam)
				}
			}
		}
	}
	return out
}

func richAspect(bold, italic bool, fs FontStyle) aspect {
	a := aspect{weight: weightNormal, italic: italic}
	if fs.Weight > 0 {
		a.weight = fs.Weight
	}
	if bold && a.weight < weightBold {
		a.weight = weightBold
	}
	return a
}

func isPUAIcon(r rune) bool {
	switch {
	case r >= 0xe0b0 && r <= 0xe0bf, r >= 0xe0d6 && r <= 0xe0d7,
		r >= 0xee00 && r <= 0xee0b, r >= 0xf5d0 && r <= 0xf60d:
		return false
	}
	return r >= 0xe000 && r <= 0xf8ff || r >= 0xf0000 && r <= 0xffffd || r >= 0x100000 && r <= 0x10fffd
}

// guards pua nerd font icons against colliding with adjacent proportional text.
func (s *fontset) puaAdjust(face *fontlib.Face, gid uint32, scale float32, xAdv fixed.Int26_6) (float32, fixed.Int26_6) {
	x0, _, x1, _, ok := face.Extents(gid)
	if !ok {
		return 0, xAdv
	}
	left := float32(x0) * scale
	inkW := float32(x1-x0) * scale
	if inkW <= 0 || inkW > float32(s.cellW*4) {
		return 0, xAdv
	}
	shiftX := float32(0)
	if left < 0 {
		shiftX = -left
	}
	minAdv := fixed.Int26_6(math.Ceil(float64(inkW+shiftX+2) * 64))
	if minAdv > xAdv {
		return shiftX, minAdv
	}
	return shiftX, xAdv
}

func (s *fontset) richMetrics(fs FontStyle, yOffPx int) (float64, fixed.Int26_6, float32) {
	em := s.met.em
	if fs.SizePt > 0 {
		if s.baseFontPt > 0 {
			em = s.met.em * (fs.SizePt / s.baseFontPt)
		} else {
			em = fs.SizePt * (96.0 / 72.0)
		}
	}
	if em <= 0 {
		em = float64(s.cellH) * 0.8
	}
	ratio := 1.0
	if s.met.em > 0 {
		ratio = em / s.met.em
	}
	halfCell := float64(s.cellH) * 0.5
	baseline := float32((float64(s.met.baseline)-halfCell)*ratio + halfCell + float64(yOffPx))
	return em, fixed.I(int(math.Round(em))), baseline
}

func (s *fontset) shapeRichChunks(runes []rune, aspects []aspect, fams []string, emSize fixed.Int26_6) []richChunk {
	if len(runes) == 0 {
		return nil
	}
	var chunks []richChunk
	for start := 0; start < len(runes); {
		end := start + 1
		for end < len(runes) && aspects[end] == aspects[start] {
			end++
		}
		line := s.shapeLineAtSize(runes[start:end], fams, aspects[start], emSize)
		chunks = append(chunks, richChunk{start: start, line: line})
		start = end
	}
	return chunks
}

func (s *fontset) measureRich(key string, spans []StyledSpan, fs FontStyle, padL, padR, yOffPx, rows int, exact bool) *Run {
	var textBuf strings.Builder
	n, size := 0, 0
	for _, sp := range spans {
		size += len(sp.Text)
		n += utf8.RuneCountInString(sp.Text)
	}
	runes := make([]rune, 0, n)
	colors := make([]color.NRGBA, 0, n)
	aspects := make([]aspect, 0, n)
	textBuf.Grow(size)

	for _, sp := range spans {
		if sp.Text == "" {
			continue
		}
		textBuf.WriteString(sp.Text)
		asp := richAspect(sp.Bold, sp.Italic, fs)
		for _, rn := range sp.Text {
			runes = append(runes, rn)
			colors = append(colors, sp.Fg)
			aspects = append(aspects, asp)
		}
	}
	if len(runes) == 0 {
		return nil
	}

	em, emSize, baseline := s.richMetrics(fs, yOffPx)
	text := textBuf.String()
	r := &Run{
		s:          s,
		text:       text,
		runes:      runes,
		aspect:     aspects[0],
		fams:       s.familiesForFont(text, fs),
		padL:       padL,
		padR:       padR,
		rows:       rows,
		rich:       true,
		neighbor:   len(spans) == 1 && spans[0].Neighbor,
		richKey:    key,
		em:         em,
		emSize:     emSize,
		baseline:   baseline,
		runeColor:  colors,
		runeAspect: aspects,
		squeeze:    1,
	}

	chunks := s.shapeRichChunks(runes, aspects, r.fams, emSize)
	r.chunks = chunks
	adv := make([]fixed.Int26_6, n)
	seen := make([]bool, n)
	for _, ch := range chunks {
		for _, out := range ch.line {
			scale := float32(em) / float32(out.Face.Upem())
			for _, g := range out.Glyphs {
				ri := ch.start + g.ClusterIndex
				xAdv := g.XAdvance
				if ri >= 0 && ri < len(runes) && isPUAIcon(runes[ri]) {
					_, xAdv = s.puaAdjust(out.Face, g.GlyphID, scale, xAdv)
				}
				seen[ri] = true
				adv[ri] += xAdv
				r.width += xAdv
			}
		}
	}
	r.cuts = make([]int, 0, n+1)
	// compact in place, keeping a cut even for a zero advance.
	r.adv = adv[:0]
	for i, ok := range seen {
		if ok {
			r.cuts = append(r.cuts, i)
			r.adv = append(r.adv, adv[i])
		}
	}
	r.cuts = append(r.cuts, len(runes))

	ell := s.shapeLineAtSize([]rune(s.ellipse), r.fams, aspects[0], emSize)
	for _, out := range ell {
		r.ellipse += out.Advance
	}

	totalPx := padL + r.width.Ceil() + padR
	r.cells = max((totalPx+s.cellW-1)/s.cellW, 1)
	if exact {
		r.originX = padL
		return r
	}
	// the shaper's advance runs a hair wider than kitty's cell, which would
	// cost a whole extra cell, so pull the glyphs in instead
	room := fixed.I((r.cells-1)*s.cellW - padL - padR)
	if r.cells > 1 && room > 0 && r.width-room <= fixed.I(len(r.adv)) {
		r.squeezeTo(room)
		r.cells--
		totalPx = padL + r.width.Ceil() + padR
	}
	slack := max(r.cells*s.cellW-totalPx, 0)
	switch {
	case padL > 0 && padR > 0:
		r.insetL = slack / 2
		r.insetR = slack - r.insetL
		r.originX = r.insetL + padL
	case padL > 0:
		r.insetL = slack
		r.originX = slack + padL
	case padR > 0:
		r.insetR = slack
	default:
		r.shift = slack / 2
	}
	return r
}

func (r *Run) squeezeTo(room fixed.Int26_6) {
	k := float64(room) / float64(r.width)
	r.squeeze = float32(k)
	r.width = 0
	for i, a := range r.adv {
		r.adv[i] = fixed.Int26_6(float64(a) * k)
		r.width += r.adv[i]
	}
	r.ellipse = fixed.Int26_6(float64(r.ellipse) * k)
}

func (r *Run) EllipsisWidth() int { return r.ellipse.Ceil() }

func (r *Run) PixelWidth() int {
	return max(1, r.padL+r.width.Ceil()+r.padR)
}

// trim at cluster boundaries in the actual space left after fitting.
func (r *Run) PixelImage(width int, cutLeft, cutRight, ellipsis bool, fg color.NRGBA) (*image.NRGBA, string) {
	if width < 1 || !r.rich {
		return nil, ""
	}
	lo, hi := r.fitPixels(width, cutLeft, cutRight, ellipsis)
	return r.richImage(lo, hi, width, cutLeft && ellipsis, cutRight && ellipsis, fg)
}

func (r *Run) richImage(lo, hi, width int, dropStart, dropEnd bool, fallbackFg color.NRGBA) (*image.NRGBA, string) {
	s := r.s
	ox := r.originX
	if lo > 0 || dropStart || (lo == 0 && hi == 0 && dropEnd) {
		ox = 0
	}
	if !dropStart && !dropEnd {
		ox += r.shift
	}
	key := "rich\x00" + r.richKey + "\x00" + strconv.Itoa(lo) + ":" + strconv.Itoa(hi) +
		":" + strconv.Itoa(width) + ":" + boolKey(dropStart) + boolKey(dropEnd) + ":" + strconv.Itoa(ox)
	if lo == hi || r.neighbor {
		key += ":" + strconv.Itoa(int(fallbackFg.R)) + "," + strconv.Itoa(int(fallbackFg.G)) +
			"," + strconv.Itoa(int(fallbackFg.B)) + "," + strconv.Itoa(int(fallbackFg.A))
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.richImages[key]; ok {
		s.tick++
		c.last = s.tick
		return c.img, key
	}

	if len(r.chunks) > 0 && r.whole(lo, hi, dropStart, dropEnd) {
		colors := r.runeColor
		if r.neighbor {
			colors = make([]color.NRGBA, len(r.runes))
			for i := range colors {
				colors[i] = fallbackFg
			}
		}
		img := s.rasterRich(r.chunks, r.runes, colors, width, r.Rows(), ox, r.em, r.baseline, r.squeeze)
		return s.keepRich(key, img)
	}
	ellRunes := []rune(s.ellipse)
	var runes []rune
	var colors []color.NRGBA
	var aspects []aspect

	if dropStart {
		fg := fallbackFg
		asp := r.aspect
		if len(r.runeColor) > 0 {
			idx := min(r.cuts[lo], len(r.runeColor)-1)
			fg = r.runeColor[idx]
			asp = r.runeAspect[idx]
		}
		for _, rn := range ellRunes {
			runes = append(runes, rn)
			colors = append(colors, fg)
			aspects = append(aspects, asp)
		}
	}
	if lo < hi && lo < len(r.cuts) && hi < len(r.cuts) {
		c0, c1 := r.cuts[lo], r.cuts[hi]
		runes = append(runes, r.runes[c0:c1]...)
		colors = append(colors, r.runeColor[c0:c1]...)
		aspects = append(aspects, r.runeAspect[c0:c1]...)
	}
	if dropEnd {
		fg := fallbackFg
		asp := r.aspect
		if len(r.runeColor) > 0 {
			idx := len(r.runeColor) - 1
			if hi > 0 && hi < len(r.cuts) && r.cuts[hi] > 0 {
				idx = min(r.cuts[hi]-1, len(r.runeColor)-1)
			}
			fg = r.runeColor[idx]
			asp = r.runeAspect[idx]
		}
		for _, rn := range ellRunes {
			runes = append(runes, rn)
			colors = append(colors, fg)
			aspects = append(aspects, asp)
		}
	}

	if r.neighbor {
		for i := range colors {
			colors[i] = fallbackFg
		}
	}
	chunks := s.shapeRichChunks(runes, aspects, r.fams, r.emSize)
	img := s.rasterRich(chunks, runes, colors, width, r.Rows(), ox, r.em, r.baseline, r.squeeze)
	return s.keepRich(key, img)
}

func (s *fontset) keepRich(key string, img *image.NRGBA) (*image.NRGBA, string) {
	s.cachePixels(s.richImages, &s.richBytes, richBudget, key, img)
	return img, key
}

func (s *fontset) rasterRich(chunks []richChunk, runes []rune, colors []color.NRGBA, width, rows, originX int, em float64, baseline, squeeze float32) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, width, max(rows, 1)*s.cellH))
	s.walkRich(chunks, runes, colors, originX, em, baseline, squeeze, func(g glyphMask, fg color.NRGBA) {
		blitColor(out, g.mask, g.offset, fg)
	})
	return out
}

func (s *fontset) walkRich(chunks []richChunk, runes []rune, colors []color.NRGBA, originX int, em float64, baseline, squeeze float32, paint func(glyphMask, color.NRGBA)) {
	x := float32(originX)
	y := baseline
	for _, ch := range chunks {
		for _, outRun := range ch.line {
			scale := float32(em) / float32(outRun.Face.Upem())
			for _, g := range outRun.Glyphs {
				ri := ch.start + g.ClusterIndex
				fg := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
				if ri >= 0 && ri < len(colors) {
					fg = colors[ri]
				}
				shiftX := float32(0)
				xAdv := g.XAdvance
				if ri >= 0 && ri < len(runes) && isPUAIcon(runes[ri]) {
					shiftX, xAdv = s.puaAdjust(outRun.Face, g.GlyphID, scale, xAdv)
				}
				gx := x + shiftX + fixedToFloat(g.XOffset)
				gy := y - fixedToFloat(g.YOffset)
				if glyph, ok := s.glyphAt(outRun.Face, g.GlyphID, em, float64(gx), float64(gy)); ok {
					paint(glyph, fg)
				}
				x += fixedToFloat(xAdv) * squeeze
			}
		}
	}
}

const (
	richBudget  = 512 << 10
	stripBudget = 256 << 10
)

// only misses under pressure need to scan. the fontset mutex covers both tables.
func (s *fontset) cachePixels(m map[string]*richCached, used *int, budget int, key string, img *image.NRGBA) {
	n := len(img.Pix)
	if n > budget {
		return
	}
	for len(m) > 0 && (len(m) >= cacheCap || *used+n > budget) {
		var oldest string
		age := s.tick + 1
		for k, c := range m {
			if c.last < age {
				oldest, age = k, c.last
			}
		}
		*used -= len(m[oldest].img.Pix)
		delete(m, oldest)
	}
	*used += n
	s.tick++
	m[key] = &richCached{img: img, last: s.tick}
}
