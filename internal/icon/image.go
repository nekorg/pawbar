package icon

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/nekorg/pawbar/internal/svg"
	xdraw "golang.org/x/image/draw"
)

type Palette struct {
	Foreground, Success, Warning, Error color.NRGBA
}

func DefaultPalette(fg color.Color) Palette {
	return Palette{
		Foreground: color.NRGBAModel.Convert(fg).(color.NRGBA),
		Success:    color.NRGBA{0x57, 0xd5, 0x8a, 255},
		Warning:    color.NRGBA{0xff, 0xbe, 0x57, 255},
		Error:      color.NRGBA{0xff, 0x60, 0x78, 255},
	}
}

// the base canvas supplies the fit bounds even when an overlay comes and goes.
type Image struct {
	image.Image
	symbolic bool
	semantic bool
	overlay  *Image
	anchor   image.Rectangle
}

func Plain(src image.Image) *Image { return &Image{Image: src} }

func (i *Image) WithOverlay(overlay *Image, anchor image.Rectangle) *Image {
	result := *i
	result.overlay = overlay
	result.anchor = anchor.Intersect(i.Bounds())
	if result.anchor.Empty() {
		result.anchor = i.Bounds()
	}
	return &result
}

func (i *Image) Symbolic() bool { return i.symbolic || i.overlay != nil && i.overlay.symbolic }
func (i *Image) Semantic() bool { return i.semantic || i.overlay != nil && i.overlay.semantic }

func (i *Image) mask(p Palette) image.Image {
	if !i.symbolic {
		return i.Image
	}
	b := i.Bounds()
	dst := image.NewRGBA(b)
	if !i.semantic {
		draw.DrawMask(dst, b, image.NewUniform(p.Foreground), image.Point{}, i.Image, b.Min, draw.Src)
		return dst
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := i.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			// the weights already include coverage. apply foreground alpha once.
			fg := a - min(a, r+g+bl)
			const divisor = 65535 * 255
			mix := func(f, s, w, e uint8) uint8 {
				v := fg*uint32(f) + r*uint32(s) + g*uint32(w) + bl*uint32(e)
				return uint8((min(v, a*255)*uint32(p.Foreground.A) + divisor/2) / divisor)
			}
			dst.SetRGBA(x, y, color.RGBA{
				mix(p.Foreground.R, p.Success.R, p.Warning.R, p.Error.R),
				mix(p.Foreground.G, p.Success.G, p.Warning.G, p.Error.G),
				mix(p.Foreground.B, p.Success.B, p.Warning.B, p.Error.B),
				uint8((a*uint32(p.Foreground.A) + 32767) / 65535)})
		}
	}
	return dst
}

func (i *Image) Paint(p Palette) image.Image {
	base := i.mask(p)
	if i.overlay == nil {
		return base
	}
	b := base.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, base, b.Min, draw.Src)
	badge := i.overlay.mask(p)
	side := max(1, min(i.anchor.Dx(), i.anchor.Dy())/2)
	size := badge.Bounds().Size()
	scale := float64(side) / float64(max(size.X, size.Y))
	w, h := max(1, int(math.Round(float64(size.X)*scale))), max(1, int(math.Round(float64(size.Y)*scale)))
	rect := image.Rectangle{Min: i.anchor.Max.Sub(image.Pt(w, h)), Max: i.anchor.Max}
	xdraw.CatmullRom.Scale(dst, rect, badge, badge.Bounds(), draw.Over, nil)
	return dst
}

func Load(path string, size int) (*Image, error) {
	if !RegularFile(path) {
		return nil, errors.New("icon: expected a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 16<<20 {
		return nil, errors.New("icon: invalid file")
	}
	var img image.Image
	symbolic := IsSymbolic(path)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		img, err = decodePNG(f)
	case ".svg":
		if symbolic {
			img, err = svg.DecodeSymbolic(f, size, size)
		} else {
			img, err = svg.Decode(f, size, size)
		}
	default:
		return nil, errors.New("icon: unsupported file type")
	}
	if err != nil {
		return nil, err
	}
	if !symbolic {
		return Plain(img), nil
	}
	// keep one byte per pixel for the common single-color case.
	b := img.Bounds()
	rgba, ok := img.(*image.RGBA)
	if !ok {
		rgba = image.NewRGBA(b)
		draw.Draw(rgba, b, img, b.Min, draw.Src)
	}
	for off := 0; off < len(rgba.Pix); off += 4 {
		if rgba.Pix[off]|rgba.Pix[off+1]|rgba.Pix[off+2] != 0 {
			return &Image{Image: rgba, symbolic: true, semantic: true}, nil
		}
	}
	alpha := image.NewAlpha(b)
	for j := range alpha.Pix {
		alpha.Pix[j] = rgba.Pix[4*j+3]
	}
	return &Image{Image: alpha, symbolic: true}, nil
}

func decodePNG(r io.ReadSeeker) (image.Image, error) {
	c, err := png.DecodeConfig(r)
	if err != nil {
		return nil, err
	}
	if c.Width > 4096 || c.Height > 4096 {
		return nil, errors.New("icon: oversized png")
	}
	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return png.Decode(r)
}

func PNG(data []byte) (*Image, error) {
	img, err := decodePNG(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return Plain(img), nil
}
