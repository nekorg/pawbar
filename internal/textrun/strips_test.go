package textrun

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestStripPixels(t *testing.T) {
	sh := readyShaper(t, 9, 24)
	fg := color.NRGBA{R: 47, G: 167, B: 203, A: 175}
	for _, tc := range []struct{ before, after string }{
		{"office a\u0301 भिन्न १२३४५ ", " suffix"},
		{"مرحبا بالعالم | हिन्दी ", " 日本語 👩‍💻"},
		{"", " fie fi ffi a\u0301cd क्षितिज"},
		{"نص عربي हिन्दी বাংলা ", ""},
	} {
		var prev *Run
		count := 0
		for n := range 30 {
			spans := []StyledSpan{{Text: tc.before, Fg: fg, Italic: true}, {Text: fmt.Sprintf("%02d", n), Fg: color.NRGBA{R: 255, A: 128}, Bold: true}, {Text: tc.after, Fg: fg}}
			r := sh.ShapePixels(spans, FontStyle{Proportional: true}, 3, 5, -1, 2)
			width := r.PixelWidth()
			strips := r.Strips(width, prev)
			prev = r
			if len(strips) == 0 {
				continue
			}
			count++
			want, _ := r.PixelImage(width, false, false, false, fg)
			got := image.NewNRGBA(want.Bounds())
			x := 0
			for _, im := range strips {
				draw.Draw(got, im.Bounds().Add(image.Pt(x, 0)), im, image.Point{}, draw.Src)
				x += im.Bounds().Dx()
			}
			if x != width || !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("strip mismatch at %q, width %d of %d", r.text, x, width)
			}
		}
		if count == 0 {
			t.Fatalf("no split for %q", tc)
		}
	}
}

func TestStripsReuseAndFallback(t *testing.T) {
	sh := readyShaper(t, 9, 24)
	label := func(text string) *Run {
		return sh.ShapePixels([]StyledSpan{{Text: text, Fg: color.NRGBA{A: 255}}}, FontStyle{}, 0, 0, 0, 1)
	}
	a, b, c := label("a long changing title 1"), label("a long changing title 2"), label("a long changing title 3")
	if a.Strips(a.PixelWidth(), nil) != nil {
		t.Fatal("split an unseen title")
	}
	first := b.Strips(b.PixelWidth(), a)
	next := c.Strips(c.PixelWidth(), b)
	if len(first) != 2 || len(next) != 2 || first[0] != next[0] || first[1] == next[1] {
		t.Fatal("expected only the last strip to change")
	}
	other := label("xxxxxxxxxxxxxxxxxxxxxxx")
	if other.Strips(other.PixelWidth(), c) != nil {
		t.Fatal("split an unrelated title")
	}
}
