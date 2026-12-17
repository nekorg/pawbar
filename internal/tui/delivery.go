package tui

import (
	"bytes"
	"image"
	"image/color"

	"github.com/nekorg/pawbar/internal/textrun"
	"go.rockorager.dev/vaxis"
)

type placement struct {
	im  *image.NRGBA
	src image.Rectangle
	dx  int
}

type retained struct {
	run   *textrun.Run
	width int
	sent  []placement
	base  *image.NRGBA
}

// paint order only suggests a previous label. always use this frame's anchor and z.
func (lay *Layout) paintStrips(win vaxis.Window, cp cellPx, run *textrun.Run, width, x, row int, z int32) bool {
	if width <= 0 || cp.w <= 0 || !run.Splittable() {
		return false
	}
	if lay.painted == len(lay.holds) {
		lay.holds = append(lay.holds, retained{})
	}
	h := &lay.holds[lay.painted]
	lay.painted++
	if h.run != run || h.width != width {
		h.prepare(run, width, cp.w)
	}
	for _, q := range h.sent {
		px := x + q.dx
		col, off := px/cp.w, px%cp.w
		k := lay.cachedPixels(win, imgKey{strip: q.im, ah: off}, func() image.Image { return q.im })
		win.New(col, row, lay.width-col, lay.rowCount()-row).Place(k, vaxis.Placement{Offset: image.Pt(off, 0), Z: z, Src: q.src})
	}
	return len(h.sent) > 0
}

func (h *retained) prepare(run *textrun.Run, width, cellW int) {
	parts := run.Strips(width, h.run)
	clear(h.sent)
	h.sent = h.sent[:0]
	h.run, h.width = run, width
	if len(parts) == 0 {
		im, _ := run.PixelImage(width, false, false, false, color.NRGBA{})
		if im == nil {
			h.base = nil
			return
		}
		parts = []*image.NRGBA{im}
	}
	old := h.base
	h.base = nil
	dx := 0
	for i, im := range parts {
		if i == 0 && old != nil && old != im {
			n := sharedPrefix(old, im, cellW)
			if n > 0 && (len(parts) == 1 || n == im.Rect.Dx()) {
				h.addPrefix(old, n)
				dx = n
				if n == im.Rect.Dx() {
					continue
				}
				im = cropped(im, image.Rect(n, 0, im.Rect.Dx(), im.Rect.Dy())).(*image.NRGBA)
			}
		}
		if i == len(parts)-1 && h.placeDigits(im, dx, cellW, old) {
			return
		}
		if dx == 0 {
			h.base = im
		}
		h.sent = append(h.sent, placement{im: im, dx: dx})
		dx += im.Rect.Dx()
	}
}

// keep only the original upload. a series of edits never forms a chain of crops.
func (h *retained) addPrefix(im *image.NRGBA, w int) {
	h.base = im
	q := placement{im: im}
	if w < im.Rect.Dx() {
		q.src = image.Rect(0, 0, w, im.Rect.Dy())
	}
	h.sent = append(h.sent, q)
}

// the shared edge can end between cells when the new label is shorter.
func sharedPrefix(old, im *image.NRGBA, cellW int) int {
	w := im.Rect.Dx()
	n := min(old.Rect.Dx(), w)
	if n < cellW || n*2 < w || im.Rect.Dy() != old.Rect.Dy() {
		return 0
	}
	for y := 0; y < im.Rect.Dy(); y++ {
		i, j := old.PixOffset(0, y), im.PixOffset(0, y)
		a, b := old.Pix[i:i+n*4], im.Pix[j:j+n*4]
		if bytes.Equal(a, b) {
			continue
		}
		k := 0
		for a[k] == b[k] {
			k++
		}
		n = k / 4 / cellW * cellW
		if n < cellW || n*2 < w {
			return 0
		}
	}
	return n
}

// match actual pixels, including kerning, fractional offsets and overhangs.
func (h *retained) placeDigits(im *image.NRGBA, dx, cellW int, old *image.NRGBA) bool {
	sheet, pad, digits := h.run.Digits()
	end := im.Rect.Dx() - pad
	if sheet == nil || pad < 0 || end < cellW || (pad > 0 && !blankTail(im, end)) {
		return false
	}
	limit := end
	for len(digits) > 0 && limit >= cellW {
		d := int(digits[len(digits)-1]-'0') * cellW
		if !equalRegion(im, limit-cellW, sheet, d, cellW) {
			break
		}
		limit -= cellW
		h.sent = append(h.sent, placement{sheet, image.Rect(d, 0, d+cellW, im.Rect.Dy()), dx + limit})
		digits = digits[:len(digits)-1]
	}
	if limit == end {
		return false
	}
	if limit > 0 {
		if dx == 0 && old != nil && equalRegion(old, 0, im, 0, limit) {
			h.addPrefix(old, limit)
		} else {
			prefix := cropped(im, image.Rect(0, 0, limit, im.Rect.Dy())).(*image.NRGBA)
			if dx == 0 {
				h.base = prefix
			}
			h.sent = append(h.sent, placement{im: prefix, dx: dx})
		}
	}
	return true
}

func equalRegion(a *image.NRGBA, ax int, b *image.NRGBA, bx, w int) bool {
	if ax < 0 || bx < 0 || ax+w > a.Rect.Dx() || bx+w > b.Rect.Dx() || a.Rect.Dy() != b.Rect.Dy() {
		return false
	}
	for y := 0; y < a.Rect.Dy(); y++ {
		p, q := a.PixOffset(ax, y), b.PixOffset(bx, y)
		if !bytes.Equal(a.Pix[p:p+w*4], b.Pix[q:q+w*4]) {
			return false
		}
	}
	return true
}

func blankTail(im *image.NRGBA, x int) bool {
	for y := 0; y < im.Rect.Dy(); y++ {
		for i := x; i < im.Rect.Dx(); i++ {
			if im.Pix[im.PixOffset(i, y)+3] != 0 {
				return false
			}
		}
	}
	return true
}
