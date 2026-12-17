package textrun

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestGlyphCacheLimits(t *testing.T) {
	var cache glyphCache
	put := func(i, n int) {
		cache.put(glyphKey{gid: uint32(i)}, glyphMask{mask: image.NewAlpha(image.Rect(0, 0, n, 1))})
	}
	for i := range 4 * glyphLimit {
		put(i, 1)
	}
	if len(cache.entries) != glyphLimit || cache.bytes != glyphLimit {
		t.Fatalf("after churn: %d entries, %d bytes", len(cache.entries), cache.bytes)
	}
	for i := 3 * glyphLimit; i < 4*glyphLimit; i++ {
		if _, ok := cache.entries[glyphKey{gid: uint32(i)}]; !ok {
			t.Fatalf("lost glyph %d", i)
		}
	}
	put(0, maskBudget)
	put(1, maskBudget+1)
	if len(cache.entries) != 1 || cache.entries[glyphKey{}].mask == nil || cache.bytes != maskBudget {
		t.Fatalf("after oversized mask: %d entries, %d bytes", len(cache.entries), cache.bytes)
	}
	put(2, 1)
	if len(cache.entries) != 1 || cache.bytes != 1 {
		t.Fatalf("expected to evict the full mask, got %d bytes", cache.bytes)
	}
}

func TestGlyphCacheOrigin(t *testing.T) {
	sh := readyShaper(t, 9, 24)
	r := sh.Shape("M", false, false)
	line := r.shaped[0]
	face, id := line.Face, line.Glyphs[0].GlyphID
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.glyphAt(face, id, 18, -1.25, 3.5)
	if !ok || a.mask.Bounds().Empty() {
		t.Fatal("missing coverage")
	}
	b, ok := s.glyphAt(face, id, 18, 10.75, -2.5)
	if !ok || a.id != b.id || a.mask != b.mask || b.offset.Sub(a.offset) != image.Pt(12, -6) {
		t.Fatalf("translated glyph at %v and %v did not share coverage", a.offset, b.offset)
	}
	for _, pos := range [][3]float64{{18, 10.5, -2.5}, {18, 10.75, -2.25}, {20, 10.75, -2.5}} {
		c, ok := s.glyphAt(face, id, pos[0], pos[1], pos[2])
		if !ok || a.id == c.id || a.mask == c.mask {
			t.Fatalf("incorrect coverage for %v", pos)
		}
	}
}

func TestMeasuredLineMatchesReshaping(t *testing.T) {
	sh := readyShaper(t, 9, 24)
	red, blue := color.NRGBA{R: 233, A: 255}, color.NRGBA{B: 234, A: 175}
	compare := func(r *Run, fg color.NRGBA) {
		t.Helper()
		copyRun := *r
		copyRun.chunks, copyRun.shaped = nil, nil
		for _, cut := range []bool{false, true} {
			width := r.Cells()
			if cut {
				width = max(width/2, 1)
			}
			got, _ := r.Image(width, cut, false, fg)
			clear(r.s.images)
			r.s.plainBytes = 0
			clear(r.s.richImages)
			r.s.richBytes = 0
			want, _ := copyRun.Image(width, cut, false, fg)
			if got == nil || want == nil || got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("pixels differ for %q, cut=%t", r.text, cut)
			}
		}
	}
	for _, text := range []string{"office a\u0301", "नमस्ते हिन्दी", "مرحبا 42"} {
		compare(sh.Shape(text, false, true), red)
		compare(sh.ShapeRich([]StyledSpan{{Text: text, Fg: red}, {Text: " ff", Fg: blue, Bold: true}}, FontStyle{Proportional: true}, 2, 3, 1, 2), red)
		compare(sh.ShapeRich([]StyledSpan{{Text: text, Fg: red, Neighbor: true}}, FontStyle{}, 1, 0, 0, 1), blue)
	}
}
