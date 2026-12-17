package textrun

import (
	"fmt"
	"image/color"
	"slices"
	"testing"

	"github.com/nekorg/pawbar/internal/fontlib"
)

func TestSuffixAgainstFullShaping(t *testing.T) {
	sh := readyShaper(t, 16, 40)

	for _, fs := range []FontStyle{{}, {Proportional: true, SizePt: 10.5}} {
		for _, prefix := range []string{"Neovim | long title +", "AfiA 144:", "score: 002_", "Office AV 0123456789 ", "العربية नमस्ते "} {
			for n := range 128 {
				str := fmt.Sprintf("%s%04d", prefix, n)
				span := []StyledSpan{{Text: str, Fg: color.NRGBA{G: 255, A: 255}}}
				r := sh.ShapePixels(span, fs, 3, 0, 1, 1)
				s := r.s
				s.mu.Lock()
				saved := s.lastNumeric
				s.lastNumeric = nil
				fresh := s.measureRich("fresh", span, fs, 3, 0, 1, 1, true)
				s.lastNumeric = saved
				s.mu.Unlock()
				if r.width != fresh.width || !slices.Equal(r.adv, fresh.adv) || !slices.Equal(r.cuts, fresh.cuts) || len(r.chunks) != len(fresh.chunks) {
					t.Fatalf("changed layout for %q", str)
				}
				for j, ch := range r.chunks {
					ref := fresh.chunks[j].line
					if len(ch.line) != len(ref) {
						t.Fatalf("items %q", str)
					}
					for k, line := range ch.line {
						if line.Face != ref[k].Face || len(line.Glyphs) != len(ref[k].Glyphs) {
							t.Fatalf("glyph count for %q", str)
						}
						for g, v := range line.Glyphs {
							want := ref[k].Glyphs[g]
							v.unsafe, want.unsafe = false, false
							if v != want {
								t.Fatalf("glyph %d of %q: %+v != %+v", g, str, v, want)
							}
						}
					}
				}
			}
		}
	}
}

func TestNumericSpliceGuards(t *testing.T) {
	sh := readyShaper(t, 16, 40)
	r := sh.Shape("render time 0001", false, false)
	if !fontlib.SupportsConcat() {
		t.Skip("harfbuzz has no concat flags")
	}
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	next := []rune("render time 0002")
	k, ok := numericKey(next, r.fams, r.aspect, s.size)
	if !ok || s.incrementalLine(k, next, r.fams) == nil {
		t.Fatal("expected a safe numeric splice")
	}
	prev := s.lastNumeric[k]
	prev.out.Glyphs = slices.Clone(prev.out.Glyphs)
	for i := range prev.out.Glyphs {
		prev.out.Glyphs[i].unsafe = true
	}
	s.lastNumeric[k] = prev
	if s.incrementalLine(k, r.runes, r.fams) != nil {
		t.Fatal("spliced across unsafe glyphs")
	}
	for _, text := range []string{"नमस्ते 0002", "العربية 0002", "render time", "123"} {
		if _, ok := numericKey([]rune(text), r.fams, r.aspect, s.size); ok {
			t.Fatalf("unsafe candidate %q", text)
		}
	}
}
