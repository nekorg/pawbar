package textrun

import (
	"image"
	"image/color"

	"github.com/nekorg/pawbar/internal/fontlib"
)

type sheetKey struct {
	face *fontlib.Face
	em   float64
	base float32
	fg   color.NRGBA
}

func (r *Run) Splittable() bool {
	return r != nil && r.rich && len(r.adv) > 0 && !r.neighbor && len(r.chunks) > 0 && r.cuts[0] == 0 && r.Rows() == 1
}

// the caller verifies each candidate cell against the actual shaped pixels.
func (r *Run) Digits() (*image.NRGBA, int, string) {
	if !r.Splittable() {
		return nil, 0, ""
	}
	n := len(r.runes)
	start := n
	for start > 0 && r.runes[start-1] >= '0' && r.runes[start-1] <= '9' {
		start--
	}
	if start == n {
		return nil, 0, ""
	}
	line := r.chunks[len(r.chunks)-1].line
	if len(line) == 0 {
		return nil, 0, ""
	}
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	k := sheetKey{line[len(line)-1].Face, r.em, r.baseline, r.runeColor[n-1]}
	sheet := s.sheets[k]
	if sheet == nil {
		if s.cellW <= 0 || s.cellH <= 0 || s.cellW > stripBudget/40/s.cellH {
			return nil, 0, ""
		}
		if s.sheets == nil || len(s.sheets) >= min(32, stripBudget/(40*s.cellW*s.cellH)) {
			s.sheets = make(map[sheetKey]*image.NRGBA)
		}
		sheet = image.NewNRGBA(image.Rect(0, 0, 10*s.cellW, s.cellH))
		for d := 0; d < 10; d++ {
			id, ok := k.face.Glyph(rune('0' + d))
			if !ok {
				return nil, 0, ""
			}
			g, ok := s.glyphAt(k.face, id, k.em, float64(d*s.cellW), float64(r.baseline))
			if !ok {
				return nil, 0, ""
			}
			blitColor(sheet, g.mask, g.offset, k.fg)
		}
		s.sheets[k] = sheet
	}
	return sheet, r.padR, string(r.runes[start:])
}
