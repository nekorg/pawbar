package icon

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name, body string) *Image {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16">`+body+`</svg>`), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := Load(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestRoleChannels(t *testing.T) {
	src := fixture(t, "org.example.app-symbolic-rtl.svg", `<rect width="8" height="8" fill="#777"/>
 <circle class="success" cx="12" cy="4" r="4" style="fill:currentColor"/>
 <g class="warning"><path d="M0 8h8v8H0z"/></g>
 <path class="ColorScheme-NegativeText error" d="M8 8h8v8H8z"/>`)
	if !src.Semantic() {
		t.Fatal("missing roles")
	}
	p := DefaultPalette(color.NRGBA{10, 120, 230, 255})
	out := src.Paint(p)
	for i, want := range []color.NRGBA{p.Foreground, p.Success, p.Warning, p.Error} {
		if got := color.NRGBAModel.Convert(out.At(4+i%2*8, 4+i/2*8)); got != want {
			t.Errorf("role %d got %v want %v", i, got, want)
		}
	}
	p.Foreground.A = 128
	if got := src.Paint(p).At(4, 4); got != (color.RGBA{5, 60, 115, 128}) {
		t.Errorf("premultiplication: %v", got)
	}
}

func TestTransparentCanvasAndStroke(t *testing.T) {
	p := DefaultPalette(color.White)
	for _, attrs := range []string{`fill="none" stroke="#333"`, `class="stroke"`, `class="transparent-fill foreground-stroke"`, `style="fill:none;stroke:currentColor"`} {
		src := fixture(t, "outline-symbolic.svg", `<rect width="16" height="16" fill="none"/><path `+attrs+` stroke-width="2" d="M3 3h10v10H3z"/>`)
		img := src.Paint(p)
		for _, x := range []int{0, 8} {
			if _, _, _, a := img.At(x, 8).RGBA(); a != 0 {
				t.Errorf("%s filled at %d", attrs, x)
			}
		}
		if got := img.At(3, 8); got != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%s missing stroke: %v", attrs, got)
		}
	}
}

func TestCanvasIsCentered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "regular.svg")
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="8"><rect width="16" height="8" fill="#112233"/></svg>`), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := Load(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	img := src.Paint(DefaultPalette(color.White))
	for y := range 16 {
		expected := color.RGBA{}
		if y >= 4 && y < 12 {
			expected = color.RGBA{17, 34, 51, 255}
		}
		if got := img.At(8, y); got != expected {
			t.Errorf("row %d got %v", y, got)
		}
	}
}

func TestEncodedPNG(t *testing.T) {
	for _, name := range []string{"name-symbolic.png", "name-symbolic.symbolic.png"} {
		path := filepath.Join(t.TempDir(), name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		data := image.NewNRGBA(image.Rect(0, 0, 1, 1))
		data.SetNRGBA(0, 0, color.NRGBA{0, 255, 0, 255})
		if err := png.Encode(f, data); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		src, err := Load(path, 24)
		if err != nil {
			t.Fatal(err)
		}
		palette := DefaultPalette(color.White)
		want := data.NRGBAAt(0, 0)
		if name == "name-symbolic.symbolic.png" {
			want = palette.Warning
		}
		if got := color.NRGBAModel.Convert(src.Paint(palette).At(0, 0)); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
