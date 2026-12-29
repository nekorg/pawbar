package layout

import (
	"image"
	"testing"

	"go.rockorager.dev/vaxis"
)

func TestPlacementBudget(t *testing.T) {
	win := vaxis.NewOffscreenWindowPixels(180, 1, 16, 40)
	lay := &Layout{icons: make(map[imgKey]iconEntry)}
	draw := func(key string) *vaxis.KittyImage {
		return lay.cachedPixels(win, imgKey{key: key}, func() image.Image { return image.NewNRGBA(image.Rect(0, 0, 1024, placementBudget/8192)) })
	}
	cp := cellPx{16, 40}
	lay.iconFrame++
	draw("a")
	b := draw("b")
	draw("c")
	lay.pruneIcons(cp)
	if len(lay.icons) != 3 || lay.pixelBytes != 3*placementBudget/2 {
		t.Fatal("evicted visible graphics")
	}
	lay.iconFrame++
	if draw("b") != b {
		t.Fatal("lost current image")
	}
	draw("d")
	lay.pruneIcons(cp)
	if lay.pixelBytes != placementBudget || len(lay.icons) != 2 || draw("b") != b {
		t.Fatal("incorrect eviction or double counted hit")
	}
	lay.iconFrame++
	lay.pruneIcons(cellPx{12, 28})
	if lay.pixelBytes != 0 || len(lay.icons) != 0 {
		t.Fatal("resize retained old graphics")
	}
}
