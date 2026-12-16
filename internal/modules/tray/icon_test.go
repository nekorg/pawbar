package tray

import (
	"image"
	"image/color"
	"testing"

	"github.com/nekorg/pawbar/internal/services/sni"
)

func TestDrawingBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(3, 4, 35, 36))
	img.SetNRGBA(3, 4, color.NRGBA{A: 16})
	if got := visibleBounds(img); !got.Empty() {
		t.Errorf("transparent canvas gave %v", got)
	}
	img.SetNRGBA(7, 10, color.NRGBA{A: 17})
	img.SetNRGBA(26, 25, color.NRGBA{A: 255})
	visible := visibleBounds(img)
	if visible != image.Rect(7, 10, 27, 26) {
		t.Fatalf("drawing bounds %v", visible)
	}
	logo := toLogo(visible, img.Bounds())
	if got := logo.in(image.Rect(0, 0, 64, 64)); got != image.Rect(8, 12, 48, 44) {
		t.Errorf("rescaled drawing %v", got)
	}
	img.SetNRGBA(33, 5, color.NRGBA{A: 255})
	if badge := toLogo(visibleBounds(img), img.Bounds()); badge.area() <= logo.area() {
		t.Errorf("badge shrank the logo")
	}
}

func TestDrawingSpan(t *testing.T) {
	for _, tc := range []struct{ w, side, want int }{
		{20, 20, 2}, {21, 20, 3}, {100, 20, 3}, {21, 16, 2}, {30, 0, 2},
	} {
		if got := iconSpan(image.Rect(0, 0, tc.w, 20), tc.side, 10); got != tc.want {
			t.Errorf("%+v: got %d", tc, got)
		}
	}
}

func TestThemeSizeInCacheKey(t *testing.T) {
	small, large := iconLook{size: 16, fg: color.White}, iconLook{size: 24, fg: color.White}
	item := sni.Item{IconName: "network-wireless"}
	if iconKey(item, small) == iconKey(item, large) {
		t.Fatal("theme art survived a size change")
	}
	item = sni.Item{IconPixmap: image.NewNRGBA(image.Rect(0, 0, 24, 24))}
	if iconKey(item, small) != iconKey(item, large) {
		t.Fatal("embedded pixmap depends on the theme lookup size")
	}
}
