package textrun

import (
	"fmt"
	"image/color"
	"os"
	"testing"
)

func benchFontset(b *testing.B) *fontset {
	s := newFontset(Options{KittyCmd: os.Getenv("PAWBAR_BENCH_KITTY"), FontSize: 12, Family: os.Getenv("PAWBAR_BENCH_FONT")}, 16, 40)
	if s == nil {
		b.Fatal("fontset unavailable")
	}
	return s
}

func BenchmarkFontset(b *testing.B) {
	for b.Loop() {
		benchFontset(b)
	}
}

func BenchmarkPipeline(b *testing.B) {
	fg := color.NRGBA{R: 231, G: 228, B: 223, A: 255}
	sh := &Shaper{state: benchFontset(b), loaded: true, cellW: 16, cellH: 40}
	for _, tc := range []struct {
		name, prefix string
		style        FontStyle
	}{
		{"Clock", "14:", FontStyle{}},
		{"Title", "pawbar | Neovim | internal/tui/renderer.go +", FontStyle{}},
		{"Mixed", "Kitty العربية • हिन्दी | 東京 ", FontStyle{}},
		{"Proportional", "Pawbar | text rendering ", FontStyle{Proportional: true, SizePt: 11}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			// cycle through more labels than the run and image caches hold.
			var labels [1024][]StyledSpan
			for i := range labels {
				suffix := fmt.Sprintf("%04d", i)
				if tc.name == "Clock" {
					suffix = fmt.Sprintf("%02d:%02d", i/60, i%60)
				}
				labels[i] = []StyledSpan{{Text: tc.prefix + suffix, Fg: fg}}
			}
			shape := func(i int) *Run { return sh.ShapePixels(labels[i%len(labels)], tc.style, 0, 0, 0, 1) }
			draw := func(r *Run) { r.PixelImage(r.PixelWidth(), false, false, false, fg) }
			draw(shape(0))
			b.Run("Warm", func(b *testing.B) {
				for b.Loop() {
					draw(shape(0))
				}
			})
			b.Run("Measure", func(b *testing.B) {
				i := 0
				for b.Loop() {
					shape(i)
					i++
				}
			})
			b.Run("Changing", func(b *testing.B) {
				i := 0
				for b.Loop() {
					draw(shape(i))
					i++
				}
			})
			b.Run("Clipped", func(b *testing.B) {
				i := 0
				for b.Loop() {
					r := shape(i)
					r.PixelImage(r.PixelWidth()/2, false, true, true, fg)
					i++
				}
			})
		})
	}
}
