// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package tray

import (
	_ "embed"
	"fmt"
	"image"
	"path/filepath"
	"strconv"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/services/sni"
	"github.com/nekorg/pawbar/internal/yamlx"
	"github.com/nekorg/pawbar/pkg/dbusmenukitty"
	"github.com/nekorg/pawbar/pkg/module"
)

//go:embed tray.yaml
var defaults []byte

type Options struct {
	Fit Fit `yaml:"fit"`
}

type Fit string

func (f *Fit) UnmarshalYAML(n ast.Node) error {
	switch v := yamlx.Text(n); v {
	case "drawing", "canvas":
		*f = Fit(v)
		return nil
	default:
		return fmt.Errorf("fit must be drawing or canvas, got %q", v)
	}
}

// Left click activates an item, middle click secondary-activates, right
// click opens its menu, scrolling scrolls it.
func init() {
	module.Define(func() *trayModule { return &trayModule{} }, module.Def{
		Name:     "tray",
		Doc:      "status notifier item tray",
		Items:    true,
		Defaults: defaults,
	})
}

type trayModule struct {
	svc   *sni.Service
	ctx   *module.Ctx[Options]
	items []sni.Item
	// icons caches decoded images by content key across renders, so Render
	// neither re-decodes nor hands the runtime a fresh pointer for an
	// unchanged icon (which would defeat snapshot de-duplication). A cached
	// nil marks an icon that failed to decode, so it falls back to text.
	icons map[string]image.Image
	// vis is each cached icon's visible bounds.
	vis map[string]image.Rectangle
	// logos is the smallest visible bounds seen per item and icon name.
	// drawing sizes that to the box and lets anything outside it (a badge)
	// spill into the cell, so a badge coming and going moves nothing.
	logos map[string]logoBounds
}

func (m *trayModule) Init(ctx *module.Ctx[Options]) error {
	svc, err := sni.Use(ctx)
	if err != nil {
		return err
	}
	m.svc = svc
	m.ctx = ctx
	m.icons = make(map[string]image.Image)
	m.vis = make(map[string]image.Rectangle)
	m.logos = make(map[string]logoBounds)

	m.items = svc.Items()
	module.On(ctx, svc.Events(), func(sni.Event) {
		m.items = m.svc.Items()
	})
	return nil
}

func (m *trayModule) OnMouse(ctx *module.Ctx[Options], ev module.Mouse) {
	if ev.Kind != "press" {
		return
	}
	idx, err := strconv.Atoi(ev.Region)
	if err != nil || idx < 0 || idx >= len(m.items) {
		return
	}
	item := m.items[idx]
	x, y := int32(ev.XPixel), int32(ev.YPixel)

	switch ev.Button {
	case "left":
		if err := m.svc.Activate(item, x, y); err != nil {
			ctx.Log("activate: %v", err)
		}
	case "middle":
		if err := m.svc.SecondaryActivate(item, x, y); err != nil {
			ctx.Log("secondary activate: %v", err)
		}
	case "right":
		if item.MenuPath != "" {
			dbusmenukitty.Open(ctx, ev.Anchor(), item.BusName, string(item.MenuPath))
		} else if err := m.svc.ContextMenu(item, x, y); err != nil {
			ctx.Log("context menu: %v", err)
		}
	case "scroll-up":
		if err := m.svc.Scroll(item, +120, "vertical"); err != nil {
			ctx.Log("scroll: %v", err)
		}
	case "scroll-down":
		if err := m.svc.Scroll(item, -120, "vertical"); err != nil {
			ctx.Log("scroll: %v", err)
		}
	}
}

func (m *trayModule) Render(w *module.Writer[module.None]) {
	look := iconLook{fg: iconColor(m.ctx)}
	drawing := m.ctx.Options().Fit == "drawing"
	cellW, _ := m.ctx.CellSize()
	live := make(map[string]struct{}, len(m.items))
	liveLogos := make(map[string]struct{}, len(m.items))
	for i, it := range m.items {
		id := strconv.Itoa(i)
		region := module.Region(id)
		side := m.ctx.IconBox(iconCells, id)
		look.size = side
		if look.size <= 0 {
			look.size = fallbackSize
		}
		img, key := m.icon(it, look)
		if key != "" {
			live[key] = struct{}{}
		}
		switch {
		case img == nil:
			w.Raw(labelFor(it), region)
		case drawing && !m.vis[key].Empty():
			id := it.BusName + string(it.Path) + "|" + it.IconName
			liveLogos[id] = struct{}{}
			b := img.Bounds()
			if l := toLogo(m.vis[key], b); m.logos[id] == (logoBounds{}) || l.area() < m.logos[id].area() {
				m.logos[id] = l
			}
			fit := m.logos[id].in(b)
			w.Icon(img, key, iconSpan(fit, side, cellW), region, module.IconFit(fit, iconCells))
		default:
			w.Icon(img, key, iconCells, region)
		}
	}
	// Drop decoded icons no longer referenced by any current item.
	for key := range m.icons {
		if _, ok := live[key]; !ok {
			delete(m.icons, key)
			delete(m.vis, key)
		}
	}
	for id := range m.logos {
		if _, ok := liveLogos[id]; !ok {
			delete(m.logos, id)
		}
	}
}

// icon returns the decoded image and cache key for an item, decoding on a
// cache miss. A cached nil (decode failed / no icon) returns nil so the
// caller falls back to a text label.
func (m *trayModule) icon(it sni.Item, look iconLook) (image.Image, string) {
	key := iconKey(it, look)
	if key == "" {
		return nil, ""
	}
	if img, ok := m.icons[key]; ok {
		return img, key
	}
	img := decodeIcon(it, look)
	m.icons[key] = img
	if img != nil {
		m.vis[key] = visibleBounds(img)
	}
	return img, key
}

func labelFor(it sni.Item) string {
	switch {
	case it.Title != "":
		return it.Title
	case it.Id != "":
		return it.Id
	case it.IconName != "":
		return filepath.Base(it.IconName)
	default:
		return "?"
	}
}
