package tray

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/modules/tray/sni"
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
	small, large := iconLook{pixels: 16}, iconLook{pixels: 24}
	path := t.TempDir() + "/icon.svg"
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><path d="M0 0h16v16H0z"/></svg>`), 0600); err != nil {
		t.Fatal(err)
	}
	if small.fileKey(path) == large.fileKey(path) {
		t.Fatal("theme art survived a size change")
	}
	m := testTray()
	item := sni.Item{IconPixmap: image.NewNRGBA(image.Rect(0, 0, 24, 24))}
	live := map[string]struct{}{}
	_, a := m.icon(item, small, live)
	_, b := m.icon(item, large, live)
	if a != b {
		t.Fatal("embedded pixmap depends on theme size")
	}
}

func testTray() *trayModule {
	return &trayModule{icons: map[string]*icon.Image{}, vis: map[string]image.Rectangle{}}
}

func TestTrayArtworkPriorityAndUpdates(t *testing.T) {
	dir := t.TempDir()
	const name = "pawbar-test-app"
	write := func(file, paint string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+file+".svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="`+paint+`"/></svg>`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name, "#cc3300")
	write(name+"-symbolic", "#777777")
	m := testTray()
	look := iconLook{Request: icon.Request{Size: 16, Scale: 1}, pixels: 16}
	live := map[string]struct{}{}
	pix := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	pix.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	item := sni.Item{IconThemeDir: dir, IconName: name, IconPixmap: pix}
	first, key := m.icon(item, look, live)
	if first.Symbolic() || first.At(8, 8) != (color.RGBA{204, 51, 0, 255}) {
		t.Fatal("lost regular app icon")
	}
	if again, k := m.icon(item, look, live); again != first || key != k {
		t.Fatal("uncached app icon")
	}
	write(name, "blue")
	if updated, k := m.icon(item, look, live); updated == first || k == key {
		t.Fatal("stale file")
	}
	item.IconName = dir + "/missing.svg"
	_, key = m.icon(item, look, live)
	next := image.NewNRGBA(pix.Bounds())
	item.IconPixmap = next
	if fallback, k := m.icon(item, look, live); k == key || fallback.Image != next {
		t.Fatal("stale pixmap fallback")
	}
	item.IconName = name + "-symbolic"
	sym, _ := m.icon(item, look, live)
	if !sym.Symbolic() || sym.Paint(icon.DefaultPalette(color.White)).At(8, 8) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("explicit symbolic lost")
	}
}

func TestTrayOverlayAndAttention(t *testing.T) {
	live := map[string]struct{}{}
	m := testTray()
	solid := func(c color.NRGBA) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for y := range 8 {
			for x := range 8 {
				img.SetNRGBA(x, y, c)
			}
		}
		return img
	}
	item := sni.Item{IconPixmap: solid(color.NRGBA{R: 255, A: 255}), OverlayPixmap: solid(color.NRGBA{B: 255, A: 255}), AttentionPixmap: solid(color.NRGBA{G: 255, A: 255})}
	img, key := m.icon(item, iconLook{}, live)
	painted := img.Paint(icon.Palette{})
	if painted.At(0, 0) != (color.RGBA{R: 255, A: 255}) || painted.At(7, 7) != (color.RGBA{B: 255, A: 255}) {
		t.Fatal("overlay composition")
	}
	item.Status = "NeedsAttention"
	item.OverlayPixmap = nil
	img, k := m.icon(item, iconLook{}, live)
	if key == k || img.Image != item.AttentionPixmap {
		t.Fatal("attention icon lost")
	}
	item.AttentionPixmap = nil
	img, _ = m.icon(item, iconLook{}, live)
	if img.Image != item.IconPixmap {
		t.Fatal("attention did not fall back")
	}
}
