package textrun

import (
	"image/color"
	"testing"
	"time"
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
