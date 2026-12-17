package textrun

import (
	"slices"
	"strings"

	"github.com/nekorg/pawbar/internal/fontlib"
	"golang.org/x/image/math/fixed"
)

type numberKey struct {
	prefix, families string
	a                aspect
	size             fixed.Int26_6
	n                int
}

type numericLine struct {
	runes  []rune
	out    output
	script uint32
}

func numericKey(rs []rune, f []string, a aspect, size fixed.Int26_6) (numberKey, bool) {
	if len(rs) == 1 && rs[0] == '…' {
		return numberKey{"…", strings.Join(f, "\x00"), a, size, 1}, true
	}
	if len(rs) < 6 || len(rs) > 256 || !fontlib.SupportsConcat() {
		return numberKey{}, false
	}
	end := len(rs)
	for end > 0 && rs[end-1] >= '0' && rs[end-1] <= '9' {
		end--
	}
	if end == len(rs) {
		return numberKey{}, false
	}
	for _, c := range rs[:end] {
		if c < 32 || c > 126 {
			return numberKey{}, false
		}
	}
	return numberKey{string(rs[:end]), strings.Join(f, "\x00"), a, size, len(rs)}, true
}

func (s *fontset) rememberNumber(k numberKey, rs []rune, l line, script uint32) {
	if s.lastNumeric == nil || len(s.lastNumeric) >= 64 {
		s.lastNumeric = map[numberKey]numericLine{}
	}
	s.lastNumeric[k] = numericLine{slices.Clone(rs), l[0], script}
}

func (s *fontset) incrementalLine(k numberKey, rs []rune, f []string) line {
	prev, ok := s.lastNumeric[k]
	if !ok {
		return nil
	}
	old := prev.out
	if len(old.Glyphs) != len(rs) {
		return nil
	}
	first := len(rs)
	for i, r := range rs {
		if old.Glyphs[i].ClusterIndex != i {
			return nil
		}
		if r != prev.runes[i] {
			if s.faceAt(r, old.Face, f, k.a) != old.Face {
				return nil
			}
			first = min(first, i)
		}
	}
	if first == len(rs) {
		return line{old}
	}
	start := first - 4
	if start < 1 {
		return nil
	}
	tail := old.Face.ShapeFlags(rs, start, len(rs)-start, false, prev.script, true)
	if len(tail) != len(rs)-start {
		return nil
	}
	// splice only at a safe boundary in both shapes, before the first edit.
	upem := int64(old.Face.Upem())
	cut := -1
	for i, g := range tail {
		j := start + i
		if g.Cluster != j {
			return nil
		}
		if j < first && i > 0 && !old.Glyphs[j].unsafe && !g.Unsafe {
			cut = j
			break
		}
	}
	if cut < 0 {
		return nil
	}
	o := output{Face: old.Face, Glyphs: make([]glyph, len(rs)), Advance: old.Advance}
	copy(o.Glyphs, old.Glyphs[:cut])
	for i := cut; i < len(rs); i++ {
		g := tail[i-start]
		if g.Cluster != i {
			return nil
		}
		o.Glyphs[i] = scaleGlyph(g, k.size, upem)
		o.Advance += o.Glyphs[i].XAdvance - old.Glyphs[i].XAdvance
	}

	l := line{o}
	s.rememberNumber(k, rs, l, prev.script)
	return l
}
