package textrun

import (
	"image/color"
	"testing"
	"time"

	"golang.org/x/image/math/fixed"
)

func readyShaper(t *testing.T, cw, ch int) *Shaper {
	t.Helper()
	done := make(chan struct{}, 1)
	sh := New(Options{
		FontSize: 12,
		Notify: func() {
			select {
			case done <- struct{}{}:
			default:
			}
		},
	})
	sh.SetCellSize(cw, ch)
	_ = sh.Shape("a", false, false)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shaper did not become ready")
	}
	return sh
}

func TestShapeRichMultiColorAndKerning(t *testing.T) {
	sh := readyShaper(t, 9, 24)
	red := color.NRGBA{R: 240, G: 60, B: 60, A: 255}
	blue := color.NRGBA{R: 60, G: 120, B: 245, A: 255}

	fs := FontStyle{Proportional: true}
	run := sh.ShapeRich([]StyledSpan{
		{Text: "CPU ", Fg: red},
		{Text: "42%", Fg: blue, Bold: true},
	}, fs, 4, 4, 0, 1)
	if run == nil {
		t.Fatal("ShapeRich returned nil")
	}
	if run.Cells() < 2 {
		t.Fatalf("expected >= 2 cells, got %d", run.Cells())
	}
	if run.Rows() != 1 {
		t.Fatalf("expected 1 row, got %d", run.Rows())
	}
	img, key := run.Image(run.Cells(), false, false, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	if img == nil || key == "" {
		t.Fatal("Image returned nil")
	}
	if img.Bounds().Dx() != run.Cells()*9 || img.Bounds().Dy() != 24 {
		t.Fatalf("unexpected bounds %v", img.Bounds())
	}

	var sawRed, sawBlue bool
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px := img.NRGBAAt(x, y)
			if px.A < 32 {
				continue
			}
			if px.R > 200 && px.B < 100 {
				sawRed = true
			}
			if px.B > 200 && px.R < 100 {
				sawBlue = true
			}
		}
	}
	if !sawRed || !sawBlue {
		t.Fatalf("expected both red and blue ink pixels (sawRed=%v, sawBlue=%v)", sawRed, sawBlue)
	}

	// trimming to fewer cells returns valid image with exact requested width
	trimmed, tkey := run.Image(2, false, true, red)
	if trimmed == nil || tkey == "" {
		t.Fatal("trimmed rich image nil")
	}
	if trimmed.Bounds().Dx() != 18 {
		t.Fatalf("trimmed width %d, want 18", trimmed.Bounds().Dx())
	}
}

func TestShapeRichHalfRowCentering(t *testing.T) {
	sh := readyShaper(t, 9, 20)
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}

	run := sh.ShapeRich([]StyledSpan{{Text: "Hello", Fg: white}}, FontStyle{Proportional: true}, 0, 0, 10, 2)
	if run == nil {
		t.Fatal("ShapeRich returned nil")
	}
	if run.Rows() != 2 {
		t.Fatalf("Rows() = %d, want 2", run.Rows())
	}
	img, _ := run.Image(run.Cells(), false, false, white)
	if img == nil {
		t.Fatal("Image returned nil")
	}
	if img.Bounds().Dy() != 40 {
		t.Fatalf("height = %d, want 40", img.Bounds().Dy())
	}

	minY, maxY := 40, -1
	for y := 0; y < 40; y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if img.NRGBAAt(x, y).A > 32 {
				minY = min(minY, y)
				maxY = max(maxY, y)
			}
		}
	}
	if minY > maxY {
		t.Fatal("empty raster")
	}
	cy := float64(minY+maxY+1) * 0.5
	// centered across 2 rows of 20px => center should be near 20px (well below 10px row-0 center)
	if cy < 15.0 || cy > 27.0 {
		t.Fatalf("expected ink centered near y=20, got minY=%d maxY=%d cy=%.1f", minY, maxY, cy)
	}
}

func richAdvance(t *testing.T, text string) fixed.Int26_6 {
	t.Helper()
	sh := readyShaper(t, 200, 40)
	run := sh.ShapeRich([]StyledSpan{{Text: text, Bold: true, Fg: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}}, FontStyle{}, 0, 0, 10, 2)
	if run == nil {
		t.Fatal("ShapeRich returned nil")
	}
	return run.width
}

func inkSpan(t *testing.T, run *Run) (int, int, int) {
	t.Helper()
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	img, _ := run.Image(run.Cells(), false, false, white)
	if img == nil {
		t.Fatal("Image returned nil")
	}
	lo, hi := img.Bounds().Dx(), -1
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if img.NRGBAAt(x, y).A > 32 {
				lo, hi = min(lo, x), max(hi, x)
			}
		}
	}
	if lo > hi {
		t.Fatal("empty raster")
	}
	return lo, hi, img.Bounds().Dx()
}

func TestShapeRichFitsSubpixelOvershoot(t *testing.T) {
	w := richAdvance(t, "000")
	cw := (w.Ceil() + 2) / 3
	if fixed.I(3*cw) >= w {
		cw = (w.Ceil() - 1) / 3
	}
	if w-fixed.I(3*cw) > fixed.I(3) {
		t.Skipf("advance %v too far from a whole cell for this font", w)
	}
	sh := readyShaper(t, cw, 40)
	run := sh.ShapeRich([]StyledSpan{{Text: "000", Bold: true, Fg: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}}, FontStyle{}, 0, 0, 10, 2)
	if run.Cells() != 3 {
		t.Fatalf("cells = %d, want 3 (advance %v, cell %d)", run.Cells(), w, cw)
	}
	if lo, hi, dx := inkSpan(t, run); lo < 0 || hi >= dx {
		t.Fatalf("ink %d..%d outside %d", lo, hi, dx)
	}
}

func TestShapeRichCentersSlack(t *testing.T) {
	sh := readyShaper(t, 50, 40)
	run := sh.ShapeRich([]StyledSpan{{Text: "4", Bold: true, Fg: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}}, FontStyle{}, 0, 0, 10, 2)
	if run.Cells() != 1 {
		t.Fatalf("cells = %d, want 1", run.Cells())
	}
	lo, hi, dx := inkSpan(t, run)
	if off := float64(lo+hi+1)/2 - float64(dx)/2; off < -3 || off > 3 {
		t.Fatalf("ink %d..%d in %d is off center by %.1f", lo, hi, dx, off)
	}
}

func TestShapeRichKeepsRealOverflow(t *testing.T) {
	w := richAdvance(t, "000")
	cw := (w.Floor() - 9) / 3
	sh := readyShaper(t, cw, 40)
	run := sh.ShapeRich([]StyledSpan{{Text: "000", Bold: true, Fg: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}}, FontStyle{}, 0, 0, 10, 2)
	if run.squeeze != 1 {
		t.Fatalf("squeeze = %v, want 1 for a %v run in %dpx cells", run.squeeze, w, cw)
	}
	if lo, hi, dx := inkSpan(t, run); hi >= dx || lo < 0 {
		t.Fatalf("ink %d..%d outside %d", lo, hi, dx)
	}
}
