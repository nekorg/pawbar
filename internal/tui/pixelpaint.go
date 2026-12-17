package tui

import (
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"strings"

	"github.com/nekorg/pawbar/internal/textrun"
	"go.rockorager.dev/vaxis"
)

// kitty addresses the anchor cell and the offset within it independently.
func (lay *Layout) placeGraphic(win vaxis.Window, cp cellPx, x, y int, z int32, img *vaxis.KittyImage) {
	col, row := x/cp.w, y/cp.h
	win.New(col, row, lay.width-col, lay.rowCount()-row).Place(img, vaxis.Placement{Offset: image.Pt(x%cp.w, y%cp.h), Z: z})
}

func (lay *Layout) cachedPixels(win vaxis.Window, key imgKey, makeImage func() image.Image) *vaxis.KittyImage {
	entry, ok := lay.icons[key]
	if !ok {
		img := makeImage()
		entry.img = win.Vx.NewKittyPixels(img)
		entry.pixels = img.Bounds().Dx() * img.Bounds().Dy() * 4
		lay.pixelBytes += entry.pixels
	}
	entry.lastFrame = lay.iconFrame
	lay.icons[key] = entry
	return entry.img
}

func (lay *Layout) paintRect(win vaxis.Window, cp cellPx, x, y, w, h int, ink color.NRGBA, z int32) {
	if w < 1 || h < 1 || ink.A == 0 {
		return
	}
	// vaxis identifies placements of the same graphic by the anchor cell.
	key := imgKey{key: "rect\x00" + strconv.Itoa(int(ink.R)<<16|int(ink.G)<<8|int(ink.B)), w: w, h: h, y: y % cp.h, ah: x % cp.w}
	k := lay.cachedPixels(win, key, func() image.Image {
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
		return dst
	})
	lay.placeGraphic(win, cp, x, y, z, k)
}

func (lay *Layout) paintTextPixels(win vaxis.Window, cp cellPx, c cell, row int, z int32) {
	t := c.txt
	if !t.cutLeft && !t.cutRight && lay.paintStrips(win, cp, t.run, c.advance, c.x, row, z) {
		return
	}
	fg := lay.fgOf(c.c.Style)
	var img *image.NRGBA
	var name string
	if t.icon {
		img, name = t.run.Image(t.run.Cells(), false, false, fg)
	} else {
		img, name = t.run.PixelImage(c.advance, t.cutLeft, t.cutRight, t.ellipsis, fg)
	}
	if img == nil {
		return
	}
	k := lay.cachedPixels(win, imgKey{key: name, w: cp.w, h: cp.h * t.run.Rows(), ah: c.x % cp.w}, func() image.Image { return img })
	lay.placeGraphic(win, cp, c.x, row*cp.h, z, k)
}

// keep the terminal's cell advances when a gap shifts native text off-grid.
func (lay *Layout) shiftedText(line []cell) (cell, int) {
	v := line[0]
	var str strings.Builder
	str.WriteString(v.c.Grapheme)
	last := 1
	for ; last < len(line); last++ {
		n := line[last]
		if n.txt != nil || n.img != nil || n.c.Size != 0 || n.c.Style != v.c.Style || n.hit != v.hit || n.gap != v.gap || n.padL != 0 || n.padR != 0 {
			break
		}
		str.WriteString(n.c.Grapheme)
		v.advance += n.advance
	}
	span := lay.styledSpan(str.String(), v.c.Style)
	if r := lay.shaper.ShapePixels([]textrun.StyledSpan{span}, textrun.FontStyle{}, 0, 0, 0, 1); r != nil {
		v.txt = &textCell{run: r}
	}
	return v, last
}

func (lay *Layout) paintInk(win vaxis.Window, cp cellPx, line []cell, row int, z int32) {
	for i := 0; i < len(line); {
		v := line[i]
		i++
		switch {
		case v.img != nil:
			lay.drawIconAt(win, v.x/cp.w, row, v.img, cp, v.x%cp.w, z)
			continue
		case v.c.Attribute&vaxis.AttrInvisible != 0:
			continue
		case v.c.Size != 0:
			col := min((v.x+cp.w/2)/cp.w, lay.width-cellColsNative(v))
			if col >= 0 {
				v.c.Background = 0
				win.SetMulticell(col, row, v.c)
			}
			continue
		case v.txt == nil && (v.c.Grapheme == "" || v.c.Grapheme == " "):
		case v.txt == nil && v.x%cp.w == 0 && z == 1:
			v.c.Background = 0
			win.SetCell(v.x/cp.w, row, v.c)
			continue
		case v.txt == nil:
			var n int
			v, n = lay.shiftedText(line[i-1:])
			i += n - 1
		}
		if v.txt != nil {
			lay.paintTextPixels(win, cp, v, row, z)
		}
		if v.c.UnderlineStyle != vaxis.UnderlineOff {
			col := v.c.UnderlineColor
			if col == 0 {
				col = v.c.Foreground
			}
			lay.paintRect(win, cp, v.x, (row+1)*cp.h-2, v.advance, 1, lay.fgOf(vaxis.Style{Foreground: col}), z+1)
		}
		if v.c.Attribute&vaxis.AttrStrikethrough != 0 {
			lay.paintRect(win, cp, v.x, row*cp.h+cp.h/2, v.advance, 1, lay.fgOf(v.c.Style), z+1)
		}
	}
}

func (lay *Layout) paintPixels(win vaxis.Window, cp cellPx) {
	if cp.w <= 0 || cp.h <= 0 {
		return
	}
	for row, line := range lay.state {
		z := int32(1)
		covered := 0
		for i := 0; i < len(line); {
			c := line[i]
			// each backwards step puts the new background above the previous ink.
			if i > 0 {
				prev := line[i-1]
				if prev.hit.Side != c.hit.Side {
					z, covered = 1, 0
				} else if c.x < prev.x+prev.advance {
					covered = max(covered, prev.x+prev.advance)
					z += 4
				} else if c.x >= covered {
					z = 1
				}
			}
			end := i + 1
			right := c.x + c.advance
			for end < len(line) && (z == 1 || right < covered) && line[end].x == right && line[end].hit.Side == c.hit.Side && line[end].c.Background == c.c.Background && line[end].c.Size == c.c.Size {
				right += line[end].advance
				end++
			}
			if c.c.Background != 0 {
				bg := lay.fgOf(vaxis.Style{Foreground: c.c.Background})
				layer := z - 2
				if c.c.Size != 0 {
					layer = -1
				}
				lay.paintRect(win, cp, c.x, row*cp.h, right-c.x, cp.h, bg, layer)
			}
			lay.paintInk(win, cp, line[i:end], row, z)
			i = end
		}
	}
}
