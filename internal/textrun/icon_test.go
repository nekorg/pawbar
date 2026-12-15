package textrun

import (
	"image/color"
	"math"
	"testing"
	"time"
)

func TestIconIsInkCentered(t *testing.T) {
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
	sh.SetCellSize(9, 24)
	// trigger async fontset load
	_ = sh.Icon('\U000f0426', 2)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shaper did not become ready")
	}

	fg := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	for _, r := range []rune{'\U000f0426', '\U000f04c5'} {
		run := sh.Icon(r, 2)
		if run == nil {
			t.Skipf("no font outline for %U", r)
		}
		img, key := run.Image(2, false, false, fg)
		if img == nil || key == "" {
			t.Fatalf("%U: nil image", r)
		}
		b := img.Bounds()
		if b.Dx() != 18 || b.Dy() != 24 {
			t.Fatalf("%U: size %dx%d, want 18x24", r, b.Dx(), b.Dy())
		}
		minX, maxX := b.Max.X, b.Min.X
		minY, maxY := b.Max.Y, b.Min.Y
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if img.NRGBAAt(x, y).A > 32 {
					minX, maxX = min(minX, x), max(maxX, x)
					minY, maxY = min(minY, y), max(maxY, y)
				}
			}
		}
		if minX > maxX {
			t.Fatalf("%U: empty raster", r)
		}
		cx := float64(minX+maxX+1) * 0.5
		cy := float64(minY+maxY+1) * 0.5
		t.Logf("%U: ink x=[%d..%d] (cx=%.1f) y=[%d..%d] (cy=%.1f)", r, minX, maxX, cx, minY, maxY, cy)
		if math.Abs(cx-9.0) > 1.0 {
			t.Errorf("%U: horizontal center %.1f, want ~9.0", r, cx)
		}
		if math.Abs(cy-12.0) > 1.0 {
			t.Errorf("%U: vertical center %.1f, want ~12.0", r, cy)
		}
		// partially trimmed icon drops cleanly
		if trim, _ := run.Image(1, false, true, fg); trim != nil {
			t.Errorf("%U: expected nil for trimmed 1-cell icon", r)
		}
	}
}
