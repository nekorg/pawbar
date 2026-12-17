package tui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/textrun"
)

func TestSharedPrefix(t *testing.T) {
	old := image.NewNRGBA(image.Rect(0, 0, 53, 12))
	im := image.NewNRGBA(image.Rect(0, 0, 41, 12))
	if got := sharedPrefix(old, im, 9); got != 41 {
		t.Fatalf("shorter image: %d", got)
	}
	im.SetNRGBA(40, 0, color.NRGBA{A: 1})
	im.SetNRGBA(31, 11, color.NRGBA{R: 1})
	if got := sharedPrefix(old, im, 9); got != 27 {
		t.Fatalf("last row: %d", got)
	}
	im.SetNRGBA(16, 8, color.NRGBA{A: 1})
	if got := sharedPrefix(old, im, 9); got != 0 {
		t.Fatalf("tiny prefix: %d", got)
	}
	if got := sharedPrefix(old, image.NewNRGBA(image.Rect(0, 0, 53, 11)), 9); got != 0 {
		t.Fatal("height mismatch")
	}
}

func TestRetainedPixelsMatchWholeRun(t *testing.T) {
	sh := readyTestShaper(t)
	cw, _ := sh.CellSize()
	var h retained
	reused := 0
	for i := range 96 {
		text := fmt.Sprintf("Neovim | a variable length title %s %04d", strings.Repeat("+", i%10), i)
		switch i % 16 {
		case 8:
			text = "Neovim | a variable length"
		case 9:
			text = "Neovim | a variable length title हिन्दी العربية"
		case 10:
			text = "小"
		case 11:
			text = "11:22:33"
		case 12:
			text = "11:22:34"
		}
		fg := color.NRGBA{R: 220, B: 97, A: 190}
		if i%13 == 0 {
			fg.G = 255
		}
		r := sh.ShapePixels([]textrun.StyledSpan{{Text: text, Fg: fg, Italic: i%11 == 0}}, textrun.FontStyle{Proportional: i >= 48}, 3, 4, 0, 1)
		w := r.PixelWidth()
		want, _ := r.PixelImage(w, false, false, false, fg)
		old := h.base
		h.prepare(r, w, cw)
		out := image.NewNRGBA(want.Bounds())
		for _, p := range h.sent {
			src := p.src
			if src.Empty() {
				src = p.im.Rect
			} else if p.im == old {
				reused++
			}
			dst := src.Sub(src.Min).Add(image.Pt(p.dx, 0))
			if !src.In(p.im.Rect) || !dst.In(out.Rect) {
				t.Fatalf("invalid placement for %q: %v -> %v", text, src, dst)
			}
			draw.Draw(out, dst, p.im, src.Min, draw.Src)
		}
		if !bytes.Equal(out.Pix, want.Pix) {
			t.Fatalf("changed pixels for %q", text)
		}
	}
	if reused == 0 {
		t.Fatal("never reused a source rectangle")
	}
}

func TestVariableTitleUploads(t *testing.T) {
	sh := readyTestShaper(t)
	cw, _ := sh.CellSize()
	var h retained
	var uploaded, whole int
	seen := map[*image.NRGBA]bool{}
	for i := range 20 {
		text := "Neovim | changing title | " + strings.Repeat("x", i)
		r := sh.ShapePixels([]textrun.StyledSpan{{Text: text, Fg: color.NRGBA{A: 255}}}, textrun.FontStyle{}, 3, 4, 0, 1)
		w := r.PixelWidth()
		im, _ := r.PixelImage(w, false, false, false, color.NRGBA{})
		whole += len(im.Pix)
		h.prepare(r, w, cw)
		for _, p := range h.sent {
			if !seen[p.im] {
				uploaded += len(p.im.Pix)
				seen[p.im] = true
			}
		}
	}
	t.Logf("unique pixels: %d bytes, whole runs: %d bytes", uploaded, whole)
	if uploaded*2 >= whole {
		t.Fatal("expected shared prefix uploads")
	}
}
