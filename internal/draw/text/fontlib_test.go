package text

import "testing"

func TestRoundTrip(t *testing.T) {
	if err := LoadLibraries("kitty"); err != nil {
		t.Fatal(err)
	}
	t.Logf("harfbuzz %s, hinting flags %#x", Version(), hinting)
	m, ok := MatchFamily("monospace", 0, false)
	if !ok {
		t.Fatal("no monospace")
	}
	f, err := Open(m.Path, m.Index)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("monospace: %s:%d upem %d", m.Path, m.Index, f.Upem())
	gid, ok := f.Glyph('A')
	if !ok {
		t.Fatal("no A")
	}
	if _, ok := MatchFamily("No Such Family Anywhere", 0, false); ok {
		t.Error("a missing family matched")
	}
	d, ok := MatchRune("", 0, false, 'न')
	if !ok {
		t.Skip("no devanagari font")
	}
	df, err := Open(d.Path, d.Index)
	if err != nil {
		t.Fatal(err)
	}
	txt := []rune("नमस्ते")
	g := df.Shape(txt, 0, len(txt), false, Script('न'))
	t.Logf("devanagari %s: %d runes -> %d glyphs %+v", d.Path, len(txt), len(g), g)
	if len(g) == 0 || len(g) >= len(txt)+2 {
		t.Errorf("odd glyph count %d", len(g))
	}
	img, l, top, ok := f.Render(gid, 16, 0.25, 0)
	if !ok {
		t.Fatal("render failed")
	}
	ink := 0
	for _, p := range img.Pix {
		if p > 0 {
			ink++
		}
	}
	t.Logf("A at 16px: %v left %d top %d ink px %d", img.Bounds(), l, top, ink)
	if ink == 0 || top < 8 || top > 16 {
		t.Errorf("implausible raster")
	}
	if !ScriptRTL(Script('م')) || ScriptRTL(Script('a')) {
		t.Error("script direction wrong")
	}
}
