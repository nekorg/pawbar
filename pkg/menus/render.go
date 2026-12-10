// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/codelif/xdgicons/missing"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/svg"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"go.rockorager.dev/vaxis"
	"golang.org/x/image/colornames"
)

// The canonical list-menu row: a fixed-width gutter holding the item's
// toggle mark, glyph or icon (centered), then the label, then a right
// pad whose last cell holds the submenu arrow. Labels always start at
// column gutterCells, in every menu.
const (
	iconSize       = 32
	iconCellWidth  = 2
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
	icons map[int32]*vaxis.KittyImage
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
	r := &listRenderer{win: win, fg: fg, theme: theme, icons: make(map[int32]*vaxis.KittyImage)}
	if size := win.Vx.Size(); size.Cols > 0 && size.Rows > 0 {
		r.cellW = size.XPixel / size.Cols
		r.cellH = size.YPixel / size.Rows
	}
	return r
}

func (r *listRenderer) baseStyle() vaxis.Style {
	var st vaxis.Style
	if r.theme.HasBg {
		st.Background = vaxis.HexColor(r.theme.Bg)
	}
	if r.theme.HasFg {
		st.Foreground = vaxis.HexColor(r.theme.Fg)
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
	padY := max(r.theme.PadY, 0)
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
	padX := max(r.theme.PadX, 0)
	inner := max(w-2*padX, 0)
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

func (r *listRenderer) itemStyle(it *wire.Item, row int, st *listState) vaxis.Style {
	style := r.baseStyle()
	switch {
	case row == st.row:
		if st.mousePressed {
			if r.theme.HasPressBg {
				style.Background = vaxis.HexColor(r.theme.PressBg)
			} else if r.theme.HasHoverBg {
				style.Background = vaxis.HexColor(r.theme.HoverBg)
			} else {
				style.Background = vaxis.ColorBlue
			}
			if r.theme.HasPressFg {
				style.Foreground = vaxis.HexColor(r.theme.PressFg)
			} else if r.theme.HasHoverFg {
				style.Foreground = vaxis.HexColor(r.theme.HoverFg)
			}
		} else {
			if r.theme.HasHoverBg {
				style.Background = vaxis.HexColor(r.theme.HoverBg)
			} else {
				style.Background = vaxis.ColorGray
			}
			if r.theme.HasHoverFg {
				style.Foreground = vaxis.HexColor(r.theme.HoverFg)
			}
		}
	case row == st.openRow:
		// The row an open submenu hangs from stays lit while the pointer is
		// over in it, where this panel has no row of its own selected.
		if r.theme.HasHoverBg {
			style.Background = vaxis.HexColor(r.theme.HoverBg)
		} else {
			style.Background = vaxis.ColorGray
		}
		if r.theme.HasHoverFg {
			style.Foreground = vaxis.HexColor(r.theme.HoverFg)
		}
	}
	if it.Disabled {
		style = r.baseStyle()
		if r.theme.HasDisabled {
			style.Foreground = vaxis.HexColor(r.theme.DisabledFg)
		} else {
			style.Attribute |= vaxis.AttrDim
		}
	}
	return style
}

func (r *listRenderer) drawItem(it *wire.Item, row, winRow int, st *listState) {
	style := r.itemStyle(it, row, st)
	iconColor := r.fg
	if (row == st.row || row == st.openRow) && !it.Disabled {
		if st.mousePressed && r.theme.HasPressFg {
			iconColor = color.RGBA{R: uint8(r.theme.PressFg >> 16), G: uint8(r.theme.PressFg >> 8), B: uint8(r.theme.PressFg), A: 255}
		} else if r.theme.HasHoverFg {
			iconColor = color.RGBA{R: uint8(r.theme.HoverFg >> 16), G: uint8(r.theme.HoverFg >> 8), B: uint8(r.theme.HoverFg), A: 255}
		}
	}
	if it.Disabled {
		if r.theme.HasDisabled {
			iconColor = color.RGBA{R: uint8(r.theme.DisabledFg >> 16), G: uint8(r.theme.DisabledFg >> 8), B: uint8(r.theme.DisabledFg), A: 255}
		} else {
			iconColor = colornames.Gray
		}
	}

	// Background first so the highlight spans the full row.
	w, _ := r.win.Size()
	padX := max(r.theme.PadX, 0)
	r.win.Println(winRow, vaxis.Segment{Text: strings.Repeat(" ", w), Style: style})

	inner := max(w-2*padX, 0)
	if inner > 0 {
		r.win.New(padX, winRow, inner, 1).Println(0, vaxis.Segment{Text: gutterText(it) + it.Label, Style: style})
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

func (r *listRenderer) renderIcon(it *wire.Item, row, padX int, defaultColor color.Color) {
	kimg, cached := r.icons[it.ID]

	var img image.Image
	if !cached {
		var err error
		switch {
		case it.IconData != nil:
			img, err = png.Decode(bytes.NewReader(it.IconData))
			if err != nil {
				img = missing.GenerateMissingIconBroken(iconSize, defaultColor)
			}
		case it.IconPath != "":
			img, err = loadIcon(it.IconPath, it.IconName, defaultColor)
			if err != nil {
				img = missing.GenerateMissingIcon(iconSize, defaultColor)
			}
		default:
			return
		}
	}

	if r.cellW > 0 && r.cellH > 0 {
		// Scale the icon to fit one row (with a small inset) and
		// center it pixel-precisely across the gutter. The absolute
		// offset splits into an anchor cell plus an intra-cell rest,
		// because the kitty X placement key must stay below one cell.
		gutterW := gutterCells * r.cellW
		if !cached {
			kimg = r.win.Vx.NewKittyGraphic(img)
			kimg.ResizePixels(gutterW-2*iconInset, r.cellH-2*iconInset)
			r.icons[it.ID] = kimg
		}
		pw, ph := kimg.PixelSize()
		ox := (gutterW - pw) / 2
		col := ox / r.cellW
		xOff := ox % r.cellW
		yOff := (r.cellH - ph) / 2
		kimg.SetOffset(xOff, yOff)
		logging.Log.Debug().Msgf(
			"menus: icon cell=%dx%d px=%dx%d gutter=%d col=%d off=(%d,%d)",
			r.cellW, r.cellH, pw, ph, gutterW, col, xOff, yOff)
		kimg.Draw(r.win.New(padX+col, row, gutterCells-col, iconCellHeight))
		return
	}

	// No pixel metrics: fall back to cell-level placement, biased
	// toward the label side when the leftover space is odd.
	if !cached {
		kimg = r.win.Vx.NewKittyGraphic(img)
		kimg.Resize(iconCellWidth, iconCellHeight)
		r.icons[it.ID] = kimg
	}
	iw, ih := kimg.CellSize()
	x := 0
	if iw < gutterCells {
		x = (gutterCells - iw + 1) / 2
	}
	kimg.Draw(r.win.New(padX+x, row, iw, ih))
}

func loadIcon(path, name string, c color.Color) (image.Image, error) {
	isSymbolic := IsSymbolic(name)
	ext := strings.ToLower(filepath.Ext(path))

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("error opening file %s: %w", path, err)
	}
	defer f.Close()

	switch ext {
	case ".svg":
		if isSymbolic {
			return svg.DecodeWithColor(f, 48, 48, c)
		}
		return svg.Decode(f, 48, 48)
	case ".png":
		return png.Decode(f)
	default:
		return nil, fmt.Errorf("unsupported image format: %s", ext)
	}
}
