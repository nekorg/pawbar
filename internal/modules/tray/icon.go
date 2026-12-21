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
	"math"
	"os"

	"github.com/nekorg/pawbar/internal/icon"
	"github.com/nekorg/pawbar/internal/services/sni"
)

// iconCells is how many bar columns a rendered tray icon spans.
const iconCells = 2

// the theme needs a size before the first resize arrives.
const fallbackSize = 24

// ignore nearly transparent pixels when measuring a drawing.
const trimAlpha = 16

// maxIconCells caps how wide a trimmed wide icon may get.
const maxIconCells = 3

type iconLook struct {
	icon.Request
	pixels int
}

func (l iconLook) fileKey(path string) string {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return fmt.Sprintf("file:%q/%d/%d/%d", path, l.pixels, st.Size(), st.ModTime().UnixNano())
}

func pixmapHash(img image.Image) string {
	h := fnv.New64a()
	switch src := img.(type) {
	case *image.NRGBA:
		h.Write(src.Pix)
	case *image.RGBA:
		h.Write(src.Pix)
	default:
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, a := img.At(x, y).RGBA()
				h.Write([]byte{byte(r >> 8), byte(g >> 8), byte(bl >> 8), byte(a >> 8)})
			}
		}
	}
	b := img.Bounds()
	_, _ = fmt.Fprintf(h, "%T/%dx%d", img, b.Dx(), b.Dy())
	return fmt.Sprintf("%x", h.Sum64())
}

func (m *trayModule) source(name, dir string, pixmap image.Image, look iconLook, live map[string]struct{}) (*icon.Image, string) {
	load := func(path string) (*icon.Image, string) {
		if path == "" {
			return nil, ""
		}
		key := look.fileKey(path)
		if key == "" {
			return nil, ""
		}
		img := m.icons[key]
		if img == nil {
			var err error
			img, err = icon.Load(path, look.pixels)
			if err != nil {
				return nil, ""
			}
			m.icons[key] = img
		}
		live[key] = struct{}{}
		return img, key
	}
	for _, candidate := range []string{name, icon.Alternate(name)} {
		if candidate != "" {
			for _, path := range look.Local(dir, candidate) {
				if img, key := load(path); img != nil {
					return img, key
				}
			}
			if img, key := load(look.Exact(candidate)); img != nil {
				return img, key
			}
		}
		if pixmap != nil {
			key := "pix:" + pixmapHash(pixmap)
			if m.icons[key] == nil {
				m.icons[key] = icon.Plain(pixmap)
			}
			live[key] = struct{}{}
			return m.icons[key], key
		}
	}
	return nil, ""
}

func (m *trayModule) icon(it sni.Item, look iconLook, live map[string]struct{}) (*icon.Image, string) {
	var img *icon.Image
	var key string
	if it.Status == "NeedsAttention" {
		img, key = m.source(it.Attention, it.IconThemeDir, it.AttentionPixmap, look, live)
	}
	if img == nil {
		img, key = m.source(it.IconName, it.IconThemeDir, it.IconPixmap, look, live)
	}
	if img == nil {
		return nil, ""
	}
	if _, ok := m.vis[key]; !ok {
		m.vis[key] = visibleBounds(img.Image)
	}
	if it.OverlayName != "" || it.OverlayPixmap != nil {
		badgeLook := look
		badgeLook.Size = max(1, look.Size/2)
		badgeLook.pixels = max(1, look.pixels/2)
		if badge, badgeKey := m.source(it.OverlayName, it.IconThemeDir, it.OverlayPixmap, badgeLook, live); badge != nil {
			combined := key + "|overlay:" + badgeKey
			if m.icons[combined] == nil {
				m.icons[combined] = img.WithOverlay(badge, m.vis[key])
				m.vis[combined] = m.vis[key]
			}
			live[combined] = struct{}{}
			return m.icons[combined], combined
		}
	}
	return img, key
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
