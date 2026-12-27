// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"slices"

	"github.com/nekorg/pawbar/pkg/module"
)

// instance is a plugin as one bar's module.
type instance struct {
	man  *Manifest
	pool *Pool
	ctx  *module.CtxCore
	h    *Holder
	view View
	mon  monitorMsg
}

func (i *instance) Init(c *module.CtxCore) error {
	i.ctx = c
	c.Declare(i.man.States)
	entry := i.man.Name
	if e := c.Entry(); e != nil {
		entry = e.EntryKey()
	}
	i.mon = monitorOf(c)
	i.h = i.pool.Attach(i.man, entry, i.man.wireOptions(c.Options()), i.mon)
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
	var on []string
	if i.view.Render != nil && i.view.Err == "" {
		on = i.view.Render.States
	}
	for _, s := range i.man.States {
		s.Set(i.ctx, slices.Contains(on, s.Name))
	}
}

func (i *instance) Hooks() module.Hooks {
	return module.Hooks{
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
		w.Chip(i.man.Name, i.view.Err)
	case r == nil || r.Hidden:
	default:
		w.Text(r.Data)
	}
}
