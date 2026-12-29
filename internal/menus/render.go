// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"context"
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/codelif/xdgicons/missing"
	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"go.rockorager.dev/vaxis"
	"golang.org/x/image/colornames"
)

// The canonical list-menu row: a fixed-width gutter holding the item's
// toggle mark, glyph or icon (centered), then the label, then a right
// pad whose last cell holds the submenu arrow. Labels always start at
// column gutterCells, in every menu.
const (
	iconSize       = 32
	iconCellHeight = 1
	gutterCells    = 3
	rightPadCells  = 2
	iconInset      = 2 // pixels of breathing room around a gutter icon
)

const submenuArrow = "►"

// listRenderer draws one list panel's items.
type listRenderer struct {
	win   vaxis.Window
	fg    color.Color
	theme wire.MenuTheme
	// pixels per cell, for pixel-precise icon placement; 0 when the
	// terminal didn't report pixel sizes.
	cellW, cellH int
	// icons caches encoded images per item: KittyImage encodes
	// asynchronously (Draw no-ops until ready, then a Redraw event
	// fires), so re-draws must place the same image, not encode a new
	// one.
	icons    map[menuIconKey]*vaxis.KittyImage
	sources  map[int32]*icon.Image
	palette  icon.Palette
	queried  bool
	resolved chan icon.Palette
}

func newListRenderer(win vaxis.Window, fg color.Color, theme wire.MenuTheme) *listRenderer {
	if theme.HasFg {
		fg = color.RGBA{
			R: uint8(theme.Fg >> 16),
			G: uint8(theme.Fg >> 8),
			B: uint8(theme.Fg),
			A: 255,
		}
	}
	r := &listRenderer{win: win, fg: fg, theme: theme, icons: make(map[menuIconKey]*vaxis.KittyImage), sources: make(map[int32]*icon.Image), palette: icon.DefaultPalette(fg)}
	if size := win.Vx.Size(); size.Cols > 0 && size.Rows > 0 {
		r.cellW = size.XPixel / size.Cols
		r.cellH = size.YPixel / size.Rows
	}
	return r
}

func (r *listRenderer) baseStyle() vaxis.Style {
	return ApplyStyle(vaxis.Style{}, r.theme.MenuStyle)
}

// ApplyStyle layers m, a theme.menus style, over st.
func ApplyStyle(st vaxis.Style, m wire.MenuStyle) vaxis.Style {
	if m.HasBg {
		st.Background = vaxis.HexColor(m.Bg)
	}
	if m.HasFg {
		st.Foreground = vaxis.HexColor(m.Fg)
	}
	for _, a := range []struct {
		bit  uint8
		attr vaxis.AttributeMask
	}{{wire.AttrBold, vaxis.AttrBold}, {wire.AttrItalic, vaxis.AttrItalic}, {wire.AttrDim, vaxis.AttrDim}} {
		if m.AttrMask&a.bit == 0 {
			continue
		}
		st.Attribute &^= a.attr
		if m.Attr&a.bit != 0 {
			st.Attribute |= a.attr
		}
	}
	if m.AttrMask&wire.AttrUnderline != 0 {
		st.UnderlineStyle = vaxis.UnderlineOff
		if m.Attr&wire.AttrUnderline != 0 {
			st.UnderlineStyle = vaxis.UnderlineSingle
		}
	}
	return st
}

// draw places every icon on every frame: vaxis deletes graphics a frame does
// not place again. unchanged placements are not resent, so this is free.
func (r *listRenderer) draw(st *listState) {
	w, h := r.win.Size()
	base := r.baseStyle()
	if r.theme.HasBg || r.theme.HasFg {
		blank := strings.Repeat(" ", w)
		for y := range h {
			r.win.Println(y, vaxis.Segment{Text: blank, Style: base})
		}
	}
	padY := max(r.theme.Pad.Top, 0)
	for i := range st.items {
		it := &st.items[i]
		if it.Separator {
			r.drawSeparator(i + padY)
		} else {
			r.drawItem(it, i, i+padY, st)
		}
	}
}

func (r *listRenderer) drawSeparator(winRow int) {
	w, _ := r.win.Size()
	padX := max(r.theme.Pad.Left, 0)
	inner := max(w-r.theme.Pad.X(), 0)
	style := r.baseStyle()
	if r.theme.HasSep {
		style.Foreground = vaxis.HexColor(r.theme.SeparatorFg)
	} else {
		style.Attribute |= vaxis.AttrDim
	}
	if inner > 0 {
		r.win.New(padX, winRow, inner, 1).Println(0, vaxis.Segment{
			Text:  strings.Repeat("─", inner),
			Style: style,
		})
	}
}

// itemStyle layers the item's state styles over the base, with fallbacks
// for states the theme leaves unstyled.
func (r *listRenderer) itemStyle(it *wire.Item, row int, st *listState) vaxis.Style {
	if it.Disabled {
		return DisabledStyle(r.theme, r.baseStyle())
	}
	if row != st.row && row != st.openRow {
		return r.baseStyle()
	}
	// the row a submenu hangs from stays lit while the pointer is in it
	return HoverStyle(r.theme, r.baseStyle(), row == st.row && st.mousePressed)
}

// HoverStyle is base under t's hover style, and its pressed one over that
// when pressed. a theme with no background for it gets gray, or blue
// pressed.
func HoverStyle(t wire.MenuTheme, base vaxis.Style, pressed bool) vaxis.Style {
	style := ApplyStyle(base, t.Hover)
	if pressed {
		style = ApplyStyle(style, t.Pressed)
	}
	if !t.Hover.HasBg && (!pressed || !t.Pressed.HasBg) {
		style.Background = vaxis.ColorGray
		if pressed {
			style.Background = vaxis.ColorBlue
		}
	}
	return style
}

// DisabledStyle is base under t's disabled style, dimmed when that sets
// neither a foreground nor an attribute.
func DisabledStyle(t wire.MenuTheme, base vaxis.Style) vaxis.Style {
	style := ApplyStyle(base, t.Disabled)
	if !t.Disabled.HasFg && t.Disabled.AttrMask == 0 {
		style.Attribute |= vaxis.AttrDim
	}
	return style
}

// itemFg is the foreground an item's icon is tinted with.
func (r *listRenderer) itemFg(it *wire.Item, row int, st *listState) color.Color {
	t := r.theme
	pick := func(layers ...wire.MenuStyle) (uint32, bool) {
		for i := len(layers) - 1; i >= 0; i-- {
			if layers[i].HasFg {
				return layers[i].Fg, true
			}
		}
		return 0, false
	}
	var (
		fg uint32
		ok bool
	)
	switch {
	case it.Disabled:
		if fg, ok = pick(t.Disabled); !ok {
			return colornames.Gray
		}
	case row == st.row && st.mousePressed:
		fg, ok = pick(t.Hover, t.Pressed)
	case row == st.row || row == st.openRow:
		fg, ok = pick(t.Hover)
	}
	if !ok {
		return r.fg
	}
	return color.RGBA{R: uint8(fg >> 16), G: uint8(fg >> 8), B: uint8(fg), A: 255}
}

func (r *listRenderer) drawItem(it *wire.Item, row, winRow int, st *listState) {
	style := r.itemStyle(it, row, st)
	iconColor := r.itemFg(it, row, st)

	// Background first so the highlight spans the full row.
	w, _ := r.win.Size()
	padX := max(r.theme.Pad.Left, 0)
	r.win.Println(winRow, vaxis.Segment{Text: strings.Repeat(" ", w), Style: style})

	inner := max(w-r.theme.Pad.X(), 0)
	if inner > 0 {
		text := vaxis.Segment{Text: gutterText(it) + it.Label, Style: style}
		// only a menu as wide as the screen has labels that don't fit
		if room := inner - rightPadCells; gutterCells+labelCells(it.Label) > room {
			r.win.New(padX, winRow, max(room, 1), 1).PrintTruncate(0, text)
		} else {
			r.win.New(padX, winRow, inner, 1).Println(0, text)
		}
	}

	if it.HasSubmenu && w-padX >= 1 {
		r.win.New(w-padX-1, winRow, 1, 1).Println(0, vaxis.Segment{Text: submenuArrow, Style: style})
	}

	if gutterMark(it) == "" &&
		(it.IconData != nil || it.IconPath != "" || it.IconName != "") {
		r.renderIcon(it, winRow, padX, iconColor)
	}
}

// gutterMark returns the item's textual gutter content, if any.
func gutterMark(it *wire.Item) string {
	switch it.Toggle {
	case wire.ToggleCheck:
		if it.Checked {
			return "✓"
		}
		return ""
	case wire.ToggleRadio:
		if it.Checked {
			return "●"
		}
		return "○"
	}
	return it.Glyph
}

// gutterText renders the gutter as exactly gutterCells columns with
// the mark centered (extra space goes to the label side).
func gutterText(it *wire.Item) string {
	mark := gutterMark(it)
	if mark == "" {
		return strings.Repeat(" ", gutterCells)
	}
	// Marks and glyphs are single-column characters.
	left := gutterCells / 2
	return strings.Repeat(" ", left) + mark + strings.Repeat(" ", gutterCells-left-1)
}

type menuIconKey struct {
	id int32
	fg color.NRGBA
}

func (r *listRenderer) release() {
	for _, graphic := range r.icons {
		graphic.Destroy()
	}
}

func menuSource(it *wire.Item, size int) *icon.Image {
	if it.IconData != nil {
		if src, err := icon.PNG(it.IconData); err == nil {
			return src
		}
	}
	for _, path := range []string{it.IconPath, it.IconFallback} {
		if path != "" {
			if src, err := icon.Load(path, size); err == nil {
				return src
			}
		}
	}
	return nil
}

func (r *listRenderer) key(it *wire.Item, fg color.Color) menuIconKey {
	src, ok := r.sources[it.ID]
	if !ok {
		side := min(gutterCells*r.cellW, r.cellH) - 2*iconInset
		if side < 1 {
			side = iconSize
		}
		src = menuSource(it, side)
		r.sources[it.ID] = src
	}
	key := menuIconKey{id: it.ID}
	if src == nil || src.Symbolic() {
		key.fg = color.NRGBAModel.Convert(fg).(color.NRGBA)
	}
	return key
}

func (r *listRenderer) paint(it *wire.Item, key menuIconKey) image.Image {
	src := r.sources[it.ID]
	if src == nil {
		if it.IconData != nil {
			return missing.GenerateMissingIconBroken(iconSize, key.fg)
		}
		return missing.GenerateMissingIcon(iconSize, key.fg)
	}
	if src.Semantic() && !r.queried {
		r.queried = true
		r.resolved = make(chan icon.Palette, 1)
		go func(vx *vaxis.Vaxis, p icon.Palette, ready chan<- icon.Palette) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			p.Resolve(func(c vaxis.Color) vaxis.Color { return vx.QueryColorContext(ctx, c) })
			ready <- p
		}(r.win.Vx, r.palette, r.resolved)
	}
	palette := r.palette
	palette.Foreground = key.fg
	return src.Paint(palette)
}

func (r *listRenderer) renderIcon(it *wire.Item, row, padX int, defaultColor color.Color) {
	if r.cellW <= 0 || r.cellH <= 0 {
		return
	}
	gutterW := gutterCells * r.cellW
	key := r.key(it, defaultColor)
	kimg, cached := r.icons[key]
	if !cached {
		kimg = r.win.Vx.NewKittyGraphic(r.paint(it, key))
		kimg.ResizePixels(gutterW-2*iconInset, r.cellH-2*iconInset)
		r.icons[key] = kimg
	}
	// kitty needs a cell anchor and an offset smaller than a cell.
	pw, ph := kimg.PixelSize()
	ox := (gutterW - pw) / 2
	col := ox / r.cellW
	xOff := ox % r.cellW
	yOff := (r.cellH - ph) / 2
	logging.Log.Debug().Msgf(
		"menus: icon cell=%dx%d px=%dx%d gutter=%d col=%d off=(%d,%d)",
		r.cellW, r.cellH, pw, ph, gutterW, col, xOff, yOff)
	r.win.New(padX+col, row, gutterCells-col, iconCellHeight).Place(kimg, vaxis.Placement{Offset: image.Pt(xOff, yOff)})
}
