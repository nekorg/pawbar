// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package textrun

import (
	"slices"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/bidi"
	"github.com/nekorg/pawbar/internal/fontlib"
	"golang.org/x/image/math/fixed"
)

// generic families fontconfig resolves to whatever the user configured
const (
	familyMonospace = "monospace"
	familySans      = "sans-serif"
)

const (
	weightNormal = 400
	weightBold   = 700
)

// aspect is the style a run asks its faces for.
type aspect struct {
	weight int
	italic bool
}

func aspectOf(bold, italic bool) aspect {
	a := aspect{weight: weightNormal, italic: italic}
	if bold {
		a.weight = weightBold
	}
	return a
}

// fontmap turns family lists into faces, through fontconfig, the way kitty
// does. Faces themselves are shared process-wide by fontlib; this only
// remembers which one each question got.
type fontmap struct {
	mu sync.Mutex
	// named are faces we registered by path under a made-up family
	named    map[string]*fontlib.Face
	byFamily map[famKey]*fontlib.Face
	byRune   map[runeKey]*fontlib.Face
}

type famKey struct {
	family string
	aspect aspect
}

type runeKey struct {
	r      rune
	family string
	aspect aspect
}

func newFontmap() *fontmap {
	return &fontmap{named: map[string]*fontlib.Face{}, byFamily: map[famKey]*fontlib.Face{}, byRune: map[runeKey]*fontlib.Face{}}
}

// register makes the face at path answer to family, whatever its own name.
// path may carry kitty's ":index" suffix.
func (fm *fontmap) register(family, path string, index int) error {
	f, err := fontlib.Open(path, index)
	if err != nil {
		return err
	}
	fm.mu.Lock()
	fm.named[family] = f
	fm.mu.Unlock()
	return nil
}

func (fm *fontmap) family(fam string, a aspect) *fontlib.Face {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if f, ok := fm.named[fam]; ok {
		return f
	}
	k := famKey{fam, a}
	if f, ok := fm.byFamily[k]; ok {
		return f
	}
	var f *fontlib.Face
	if m, ok := fontlib.MatchFamily(fam, a.weight, a.italic); ok {
		f, _ = fontlib.Open(m.Path, m.Index)
	}
	fm.byFamily[k] = f
	return f
}

// resolve picks the face for r: the first family in the list that has it,
// else whatever fontconfig finds, starting its search from the first family.
func (fm *fontmap) resolve(r rune, families []string, a aspect) *fontlib.Face {
	var first *fontlib.Face
	for _, fam := range families {
		f := fm.family(fam, a)
		if f == nil {
			continue
		}
		if first == nil {
			first = f
		}
		if _, ok := f.Glyph(r); ok {
			return f
		}
	}
	base := ""
	for _, fam := range families {
		if _, ok := fm.named[fam]; !ok {
			base = fam
			break
		}
	}
	k := runeKey{r, base, a}
	fm.mu.Lock()
	f, ok := fm.byRune[k]
	fm.mu.Unlock()
	if !ok {
		if m, found := fontlib.MatchRune(base, a.weight, a.italic, r); found {
			f, _ = fontlib.Open(m.Path, m.Index)
		}
		fm.mu.Lock()
		fm.byRune[k] = f
		fm.mu.Unlock()
	}
	if f == nil {
		// draws as notdef, which is what kitty would show too
		return first
	}
	return f
}

// glyph is one shaped glyph, positioned in 26.6 pixels at the line's size.
type glyph struct {
	unsafe       bool
	GlyphID      uint32
	ClusterIndex int
	XAdvance     fixed.Int26_6
	XOffset      fixed.Int26_6
	YOffset      fixed.Int26_6
}

// output is one run of glyphs from a single face, in visual order.
type output struct {
	Face    *fontlib.Face
	Glyphs  []glyph
	Advance fixed.Int26_6
}

// line is a shaped phrase, runs in the order they are drawn.
type line []output

// item is a stretch of text one face shapes in one direction.
type item struct {
	start, end int
	face       *fontlib.Face
	script     uint32
	level      bidi.Level
}

// shapeLineAtSize itemises runes by bidi level, script and face, shapes each
// item with harfbuzz, and lays the items out in visual order.
func (s *fontset) shapeLineAtSize(runes []rune, families []string, a aspect, size fixed.Int26_6) line {
	if len(runes) == 0 {
		return nil
	}
	key, eligible := numericKey(runes, families, a, size)
	if eligible {
		if len(runes) == 1 {
			if l := s.ellipseLines[key]; l != nil {
				return l
			}
		} else if l := s.incrementalLine(key, runes, families); l != nil {
			return l
		}
	}
	items := s.itemize(runes, families, a)
	out := make(line, 0, len(items))
	for _, it := range items {
		if it.face == nil {
			continue
		}
		rtl := it.level%2 == 1
		shaped := it.face.ShapeFlags(runes, it.start, it.end-it.start, rtl, it.script, eligible && len(runes) > 1 && len(items) == 1 && !rtl)
		upem := int64(it.face.Upem())
		o := output{Face: it.face, Glyphs: make([]glyph, len(shaped))}
		for i, g := range shaped {
			o.Glyphs[i] = scaleGlyph(g, size, upem)
			o.Advance += o.Glyphs[i].XAdvance
		}
		out = append(out, o)
	}
	if eligible && len(items) == 1 && len(out) == 1 && items[0].level%2 == 0 {
		if len(runes) == 1 && runes[0] == '…' {
			if s.ellipseLines == nil || len(s.ellipseLines) >= 64 {
				s.ellipseLines = map[numberKey]line{}
			}
			s.ellipseLines[key] = out
		} else {
			s.rememberNumber(key, runes, out, items[0].script)
		}
	}
	return out
}

func scaleGlyph(g fontlib.Shaped, size fixed.Int26_6, upem int64) glyph {
	px := func(v int) fixed.Int26_6 {
		n := int64(v) * int64(size)
		if n >= 0 {
			return fixed.Int26_6((n + upem/2) / upem)
		}
		return fixed.Int26_6((n - upem/2) / upem)
	}
	return glyph{unsafe: g.Unsafe, GlyphID: g.GID, ClusterIndex: g.Cluster, XAdvance: px(g.XAdv), XOffset: px(g.XOff), YOffset: px(g.YOff)}
}

// itemize splits runes into items and returns them in visual order.
func (s *fontset) itemize(runes []rune, families []string, a aspect) []item {
	var p bidi.Paragraph
	// direction from the first strong character, as a lone label should be
	runs := p.Segment(runes, bidi.Neutral)
	lruns := make([]bidi.Run, runs.NumRuns())
	for i := range lruns {
		lruns[i] = runs.Run(i)
	}
	scripts := resolveScripts(runes)

	var items []item
	for _, k := range visualOrder(lruns) {
		lr := lruns[k]
		first := len(items)
		var face *fontlib.Face
		for i := lr.Start; i < lr.End; {
			sc := scripts[i]
			face = nil
			j := i
			for j < lr.End && scripts[j] == sc {
				f := s.faceAt(runes[j], face, families, a)
				if face != nil && f != face {
					break
				}
				face = f
				j++
			}
			items = append(items, item{start: i, end: j, face: face, script: sc, level: lr.Level})
			i = j
		}
		// a right to left run reads its items right to left too
		if lr.Level%2 == 1 {
			slices.Reverse(items[first:])
		}
	}
	return items
}

// visualOrder is rule L2 of the bidi algorithm over whole runs: from the
// highest level down to the lowest odd one, reverse every maximal sequence of
// runs at that level or above. One line, so runs are all it has to move.
func visualOrder(runs []bidi.Run) []int {
	order := make([]int, len(runs))
	hi, lo := bidi.Level(0), bidi.Level(127)
	for i, r := range runs {
		order[i] = i
		hi, lo = max(hi, r.Level), min(lo, r.Level)
	}
	if lo%2 == 0 {
		lo++
	}
	for lvl := hi; lvl >= lo; lvl-- {
		for i := 0; i < len(order); {
			if runs[order[i]].Level < lvl {
				i++
				continue
			}
			j := i
			for j < len(order) && runs[order[j]].Level >= lvl {
				j++
			}
			slices.Reverse(order[i:j])
			i = j
		}
	}
	return order
}

// faceAt picks r's face, keeping the current one for anything that should
// not break a run on its own: marks and joiners belong to their base, and
// spaces and punctuation stay in the face around them when it has them.
func (s *fontset) faceAt(r rune, cur *fontlib.Face, families []string, a aspect) *fontlib.Face {
	if cur != nil {
		if sticky(r) {
			return cur
		}
		if _, ok := cur.Glyph(r); ok && fontlib.Script(r) == fontlib.ScriptCommon {
			return cur
		}
	}
	return s.fm.resolve(r, families, a)
}

func sticky(r rune) bool {
	switch {
	case r == 0x200c, r == 0x200d, r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc)
}

// resolveScripts gives every rune a real script: common and inherited runes
// take the script before them, or after them at the start of the text.
func resolveScripts(runes []rune) []uint32 {
	sc := make([]uint32, len(runes))
	last := uint32(0)
	for i, r := range runes {
		s := fontlib.Script(r)
		switch s {
		case fontlib.ScriptCommon, fontlib.ScriptInherited, fontlib.ScriptUnknown:
			sc[i] = last
		default:
			sc[i] = s
			last = s
		}
	}
	next := uint32(0)
	for i := len(runes) - 1; i >= 0; i-- {
		if sc[i] == 0 {
			sc[i] = next
		} else {
			next = sc[i]
		}
	}
	// all common: let harfbuzz guess
	return sc
}
