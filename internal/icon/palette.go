package icon

import (
	"image/color"

	"go.rockorager.dev/vaxis"
)

func (p *Palette) Resolve(query func(vaxis.Color) vaxis.Color) {
	resolve := func(dst *color.NRGBA, c vaxis.Color) {
		if rgb := query(c).Params(); len(rgb) == 3 {
			*dst = color.NRGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}
		}
	}
	resolve(&p.Success, vaxis.ColorGreen)
	resolve(&p.Warning, vaxis.ColorYellow)
	resolve(&p.Error, vaxis.ColorRed)
}
