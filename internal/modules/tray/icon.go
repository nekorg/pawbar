// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package tray

import (
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/codelif/xdgicons"
	"github.com/nekorg/pawbar/internal/services/sni"
	"github.com/nekorg/pawbar/internal/svg"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/nekorg/pawbar/pkg/module"
)

// iconCells is how many bar columns a rendered tray icon spans.
const iconCells = 2

// the theme needs a size before the first resize arrives.
const fallbackSize = 24

// ignore nearly transparent pixels when measuring a drawing.
const trimAlpha = 16

// maxIconCells caps how wide a trimmed wide icon may get.
const maxIconCells = 3

// iconLook is everything besides the item that a decoded icon depends on.
type iconLook struct {
	fg   color.Color
	size int
}

// iconLookup is built on first use, not at init: every pawbar panel re-execs
// this binary, so a package-level lookup is paid by every bar and every menu
// panel, most of which never resolve a tray icon at all.
var iconLookup = sync.OnceValue(func() *xdgicons.IconLookup {
	return xdgicons.NewIconLookupWithConfig(xdgicons.LookupConfig{FallbackTheme: "Adwaita"})
})

// iconColor is the color symbolic icons are recolored to: the module's
// resolved foreground, falling back to white when it is not a plain RGB
// color (e.g. terminal-default).
func iconColor(ctx *module.Ctx[Options]) color.Color {
	if ctx != nil {
		if p := ctx.ActiveBlock().Style().Foreground.Params(); len(p) == 3 {
			return color.RGBA{R: p[0], G: p[1], B: p[2], A: 255}
		}
	}
	return color.White
}

// iconKey is a cache key fully determined by what the decoded icon depends
// on, so an unchanged icon reuses the same decoded image. Empty when the
// item carries no icon.
func iconKey(it sni.Item, look iconLook) string {
	var key string
	switch {
	case it.IconName != "":
		key = "name:" + it.IconThemeDir + "|" + it.IconName + "|" + strconv.Itoa(look.size)
		if menus.IsSymbolic(it.IconName) {
			key += "|" + colorKey(look.fg)
		}
	case it.IconPixmap != nil:
		key = "pix:" + it.BusName + "|" + pixmapHash(it.IconPixmap)
	default:
		return ""
	}
	return key
}

func colorKey(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("%02x%02x%02x", uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

func pixmapHash(img image.Image) string {
	h := fnv.New64a()
	if nrgba, ok := img.(*image.NRGBA); ok {
		h.Write(nrgba.Pix)
	}
	b := img.Bounds()
	_, _ = fmt.Fprintf(h, "%dx%d", b.Dx(), b.Dy())
	return fmt.Sprintf("%x", h.Sum64())
}

// decodeIcon resolves and decodes an item's icon: a themed IconName first
// (honoring the item's IconThemePath), then its embedded IconPixmap. Nil
// when neither yields a usable image.
func decodeIcon(it sni.Item, look iconLook) image.Image {
	var img image.Image
	if it.IconName != "" {
		if path := resolveIconPath(it.IconName, it.IconThemeDir, look.size); path != "" {
			if li, err := loadIcon(path, it.IconName, look.fg); err == nil {
				img = li
			}
		}
	}
	if img == nil && it.IconPixmap != nil {
		img = it.IconPixmap
	}
	return img
}

// visibleBounds is the bounds of img's pixels above trimAlpha, empty when
// there are none.
func visibleBounds(img image.Image) image.Rectangle {
	b := img.Bounds()
	bb := image.Rectangle{Min: b.Max, Max: b.Min}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a>>8 > trimAlpha {
				bb.Min.X, bb.Min.Y = min(bb.Min.X, x), min(bb.Min.Y, y)
				bb.Max.X, bb.Max.Y = max(bb.Max.X, x+1), max(bb.Max.Y, y+1)
			}
		}
	}
	if bb.Empty() {
		return image.Rectangle{}
	}
	return bb
}

// logoBounds is visible bounds as fractions of the image, so frames of
// different pixel sizes compare.
type logoBounds struct{ x0, y0, x1, y1 float64 }

func toLogo(r, b image.Rectangle) logoBounds {
	w, h := float64(b.Dx()), float64(b.Dy())
	return logoBounds{float64(r.Min.X-b.Min.X) / w, float64(r.Min.Y-b.Min.Y) / h, float64(r.Max.X-b.Min.X) / w, float64(r.Max.Y-b.Min.Y) / h}
}

func (l logoBounds) area() float64 { return (l.x1 - l.x0) * (l.y1 - l.y0) }

func (l logoBounds) in(b image.Rectangle) image.Rectangle {
	w, h := float64(b.Dx()), float64(b.Dy())
	return image.Rect(
		b.Min.X+int(math.Floor(l.x0*w)), b.Min.Y+int(math.Floor(l.y0*h)),
		b.Min.X+int(math.Ceil(l.x1*w)), b.Min.Y+int(math.Ceil(l.y1*h)),
	)
}

// iconSpan is how many cells a logo of fit's shape needs at a side px tall
// icon box, from iconCells up to maxIconCells.
func iconSpan(fit image.Rectangle, side int, cellW float64) int {
	if side <= 0 || cellW <= 0 || fit.Dy() <= 0 {
		return iconCells
	}
	need := float64(side) * float64(fit.Dx()) / float64(fit.Dy())
	return min(max(int(math.Ceil(need/cellW-1e-9)), iconCells), maxIconCells)
}

// resolveIconPath finds a file for name, checking the item's own theme dir
// before the XDG icon themes. Mirrors the menu resolver.
func resolveIconPath(name, themeDir string, size int) string {
	if name == "" {
		return ""
	}
	if p, ok := menus.IconFile(name); ok {
		return p
	}
	if p := lookupInDir(themeDir, name); p != "" {
		return p
	}
	var icon xdgicons.Icon
	if strings.HasSuffix(name, "-symbolic") {
		icon, _ = iconLookup().FindIcon(name, size, 1)
	} else {
		icon, _ = iconLookup().FindBestIcon([]string{name + "-symbolic", name}, size, 1)
	}
	return icon.Path
}

// lookupInDir checks an SNI IconThemePath for a flat name.{svg,png} file.
func lookupInDir(dir, name string) string {
	if dir == "" {
		return ""
	}
	for _, cand := range []string{name + ".svg", name + ".png", name + "-symbolic.svg"} {
		p := filepath.Join(dir, cand)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// loadIcon decodes an icon file, recoloring symbolic SVGs to c. Mirrors the
// menu icon loader.
func loadIcon(path, name string, c color.Color) (image.Image, error) {
	isSymbolic := menus.IsSymbolic(name)
	ext := strings.ToLower(filepath.Ext(path))

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	switch ext {
	case ".svg":
		// Rasterize larger than the drawn size so the renderer's
		// high-quality downscale has detail to work with.
		if isSymbolic {
			return svg.DecodeWithColor(f, 128, 128, c)
		}
		return svg.Decode(f, 128, 128)
	case ".png":
		return png.Decode(f)
	default:
		return nil, fmt.Errorf("unsupported image format: %s", ext)
	}
}
