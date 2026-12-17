package textrun

import (
	"image"
	"image/color"
	"strconv"
	"testing"
)

func TestPixelBudget(t *testing.T) {
	s := &fontset{richImages: make(map[string]*richCached)}
	const budget = 4096
	add := func(key string, width int) {
		img := image.NewNRGBA(image.Rect(0, 0, width, 1))
		s.cachePixels(s.richImages, &s.richBytes, budget, key, img)
		sum := 0
		for _, c := range s.richImages {
			sum += len(c.img.Pix)
		}
		if sum != s.richBytes || sum > budget || len(s.richImages) > cacheCap {
			t.Fatalf("bytes %d tracked %d entries %d", sum, s.richBytes, len(s.richImages))
		}
	}
	for i := range cacheCap * 2 {
		add(strconv.Itoa(i), 1)
	}
	add("a", 512)
	add("b", 512)
	s.tick++
	s.richImages["a"].last = s.tick
	add("c", 512)
	if s.richImages["a"] == nil || s.richImages["b"] != nil {
		t.Fatal("lost recently used raster")
	}
	add("giant", 1025)
	if len(s.richImages) != 2 || s.richImages["giant"] != nil {
		t.Fatal("oversized raster displaced working set")
	}
	add("max", 1024)
	if len(s.richImages) != 1 || s.richImages["max"] == nil {
		t.Fatal("expected exact fit")
	}
}

func TestPlainBudget(t *testing.T) {
	sh := readyShaper(t, 9, 24)
	r := sh.Shape("a long label with changing foregrounds", false, false)
	for i := range 300 {
		im, _ := r.Image(r.Cells(), false, false, color.NRGBA{R: uint8(i), G: uint8(i >> 8), A: 255})
		if im == nil {
			t.Fatal("missing image")
		}
	}
	for i := range 100 {
		r = sh.Shape("a long label "+strconv.Itoa(i), false, false)
		r.Image(r.Cells(), false, false, color.NRGBA{A: 255})
	}
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := 0
	for _, c := range s.images {
		sum += len(c.mask.Pix)
		for _, img := range c.imgs {
			sum += len(img.Pix)
		}
	}
	if sum == 0 || sum > plainBudget || sum != s.plainBytes {
		t.Fatalf("cached %d, counted %d", sum, s.plainBytes)
	}
}
