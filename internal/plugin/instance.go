// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"slices"

	"github.com/nekorg/pawbar/internal/module"
)

// instance is a plugin as one bar's module.
type instance struct {
	man  *Manifest
	pool *Pool
	ctx  *module.CtxCore
	h    *Holder
	view View
	mon  monitorMsg

	icons icons
	fx    painted
}

func (i *instance) Init(c *module.CtxCore) error {
	i.ctx, i.fx.ctx = c, c
	c.Declare(i.man.States)
	entry := i.man.Name
	if e := c.Entry(); e != nil {
		entry = e.EntryKey()
	}
	i.mon = monitorOf(c)
	i.h = i.pool.Attach(i.man, entry, i.man.wireOptions(c.Options()), i.mon)
	i.h.SetMenus(c.Menus, c.Go)
	c.OnTeardown(i.h.Release)
	for _, v := range i.man.Verbs {
		c.HandleVerb(v.Name, func(a module.VerbArgs) error { return i.h.Verb(v, a) })
	}
	module.On(c, module.ChanWake(i.h.Changes(), i.h.Wake), func(struct{}) { i.update() })
	return nil
}

func monitorOf(c *module.CtxCore) monitorMsg {
	m := c.Monitor()
	w, h := c.CellSize()
	return monitorMsg{Name: m.Name, Width: m.Width, Height: m.Height, Scale: m.Scale, CellWidth: w, CellHeight: h}
}

func (i *instance) update() {
	i.view = i.h.View()
	i.fx.waits = append(i.fx.waits, i.view.fires...)
	if i.man.Items {
		return // each has its own states
	}
	var on []string
	if i.view.Render != nil && i.view.Err == "" {
		on = i.view.Render.States
	}
	for _, s := range i.man.States {
		s.Set(i.ctx, slices.Contains(on, s.Name))
	}
}

func (i *instance) Hooks() module.Hooks {
	h := module.Hooks{
		State: func(c *module.CtxCore) {
			base, cur := i.options(c)
			i.h.SetOptions(base, cur)
		},
		Config: func(c *module.CtxCore) error {
			base, cur := i.options(c)
			entry := i.man.Name
			if e := c.Entry(); e != nil {
				entry = e.EntryKey()
			}
			i.h.Reconfigure(i.man, entry, base, cur)
			i.update()
			return nil
		},
	}
	if slices.Contains(i.man.Events, "hover") {
		h.Hover = func(_ *module.CtxCore, in bool, item string) { i.h.Hover(item, in) }
	}
	if slices.Contains(i.man.Events, "mouse") {
		h.Motion = true
		h.Mouse = func(_ *module.CtxCore, ev module.Mouse) { i.h.Mouse(ev) }
	}
	return h
}

func (i *instance) options(c *module.CtxCore) (base, cur map[string]any) {
	cur = i.man.wireOptions(c.Options())
	if e := c.Entry(); e != nil {
		return i.man.wireOptions(e.BaseOptions()), cur
	}
	return cur, cur
}

func (i *instance) Render(w *module.WriterCore) {
	// a bar re-renders everything when its monitor or cell size changes
	if m := monitorOf(i.ctx); m != i.mon {
		i.mon = m
		i.h.SetMonitor(m)
	}
	switch r := i.view.Render; {
	case i.view.Err != "":
		i.fx.waits = nil
		w.Chip(i.man.Name, i.view.Err)
	case r == nil || r.Hidden:
		i.fx.waits = nil
	default:
		i.draw(w, r)
	}
}

func (i *instance) draw(w *module.WriterCore, r *Render) {
	i.icons.begin()
	fx := i.fx.begin(r)
	items := r.Items
	if !i.man.Items {
		items = []Item{r.Item}
	}
	for _, it := range items {
		var opts []module.SegOpt
		if i.man.Items {
			opts = append(opts, module.Region(it.ID), module.States(it.States...))
		}
		if fx {
			opts = append(opts, module.UseApplied(i.fx.item(i.man, r, it)))
		}
		if it.Icon != nil {
			img, key := i.icons.find(i.ctx, it.Icon, it.ID)
			switch {
			case img == nil:
				i.fx.warn("no icon %s", it.Icon)
			case it.Data == nil:
				w.Icon(img, key, it.Icon.Cells, opts...)
			default:
				opts = append(opts, module.WithIcon(img, key, it.Icon.Cells))
			}
		}
		if it.Data != nil {
			w.Text(it.Data, opts...)
		}
	}
	i.icons.end()
	if fx {
		i.fx.end()
	}
}
