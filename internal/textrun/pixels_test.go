package textrun

import (
	"image/color"
	"testing"
)

func TestPixelWidthAndTrim(t *testing.T) {
	sh := readyShaper(t, 9, 20)
	spans := []StyledSpan{{Text: "Hello world", Fg: color.NRGBA{255, 255, 255, 255}}}
	run := sh.ShapePixels(spans, FontStyle{}, 3, 2, 0, 1)
	if run == nil || run.squeeze != 1 || run.PixelWidth() != run.width.Ceil()+5 {
		t.Fatal("pixel run lost its advance or padding")
	}
	if run == sh.ShapeRich(spans, FontStyle{}, 3, 2, 0, 1) {
		t.Fatal("pixel run shared a cache key with a grid run")
	}
	for _, width := range []int{run.PixelWidth(), 37, 36, 1} {
		img, key := run.PixelImage(width, false, width < run.PixelWidth(), true, color.NRGBA{})
		if img == nil || key == "" || img.Bounds().Dx() != width {
			t.Fatalf("pixel width %d", width)
		}
	}
}
