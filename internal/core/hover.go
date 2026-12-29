// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package core

import (
	"slices"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

// hoverMenuDelay is how long the pointer rests on a module before its
// `on: hover` menu opens.
const hoverMenuDelay = 250 * time.Millisecond

// hovers is what the hovered module still has to run. Main goroutine only.
type hovers struct {
	x, y    int
	waiting []hoverWait
	// switching is bar.menus.switch_on_hover
	switching bool
	// menuKey is the button that last opened a menu
	menuKey string
}

type hoverWait struct {
	act  module.Action
	due  time.Time
	menu bool
}

// dropMenus is for a click: whatever it does, a menu popping up right after
// is not it.
func (h *hovers) dropMenus() {
	h.waiting = slices.DeleteFunc(h.waiting, func(w hoverWait) bool { return w.menu })
}

// menuAction is the first of acts that opens a menu.
func menuAction(def module.Def, acts []module.Action) (module.Action, bool) {
	for _, a := range acts {
		if a.Verb != "" && verbDef(def, a.Verb).Menu {
			return a, true
		}
	}
	return module.Action{}, false
}

func (e *Engine) pointerOn(r *runner) {
	if e.env.PointerOn == nil {
		return
	}
	if r == nil {
		// a nil *runner is not a nil owner
		e.env.PointerOn(nil)
		return
	}
	e.env.PointerOn(r)
}

func (e *Engine) menuUp() (owner any, stays bool) {
	if e.env.MenuUp == nil {
		return nil, false
	}
	return e.env.MenuUp()
}

// PointerAt records where the pointer is, which is where a hovered menu
// opens.
func (e *Engine) PointerAt(x, y int) { e.hovers.x, e.hovers.y = x, y }

// HoverMenu reports whether resting on the slot opens a menu.
func (e *Engine) HoverMenu(side Side, idx int) bool {
	r := e.runnerAt(side, idx)
	if r == nil || r.broken.Load() {
		return false
	}
	_, ok := menuAction(r.in().Def, r.in().On["hover"])
	return ok
}

// startHover runs r's hover bindings, or sets them waiting.
func (e *Engine) startHover(r *runner, region string) {
	def := r.in().Def
	owner, stays := e.menuUp()
	if stays && e.hovers.switching && owner != any(r) {
		if a, ok := e.switchAction(r); ok {
			e.runHover(r, region, a)
		}
	}
	now := time.Now()
	var ready []module.Action
	for _, a := range r.in().On["hover"] {
		opens := a.Verb != "" && verbDef(def, a.Verb).Menu
		var wait time.Duration
		if opens {
			if stays {
				continue
			}
			wait = hoverMenuDelay
		}
		if a.Delay != nil {
			wait = a.Delay.Go()
		}
		if opens && owner != nil {
			// the pointer already waited for the menu that is open
			wait = 0
		}
		if wait > 0 {
			e.hovers.waiting = append(e.hovers.waiting, hoverWait{act: a, due: now.Add(wait), menu: opens})
			continue
		}
		ready = append(ready, a)
	}
	e.runHover(r, region, ready...)
}

// switchAction is the menu r shows when an open one moves to it: the one on
// the button that opened the first, else on the next likely.
func (e *Engine) switchAction(r *runner) (module.Action, bool) {
	for _, key := range []string{e.hovers.menuKey, "left", "right", "middle", "hover"} {
		if a, ok := menuAction(r.in().Def, r.in().On[key]); ok {
			return a, true
		}
	}
	return module.Action{}, false
}

func (e *Engine) runHover(r *runner, region string, acts ...module.Action) {
	if len(acts) == 0 {
		return
	}
	e.runActions(r, acts, module.VerbArgs{Button: "hover", Region: region, XPixel: e.hovers.x, YPixel: e.hovers.y, Hover: true, Module: e.box(r, region)})
}

// HoverDue is when RunHovers next has something to do.
func (e *Engine) HoverDue() (time.Time, bool) {
	var next time.Time
	for _, w := range e.hovers.waiting {
		if next.IsZero() || w.due.Before(next) {
			next = w.due
		}
	}
	return next, !next.IsZero()
}

// RunHovers runs the hover bindings whose delay is over.
func (e *Engine) RunHovers(now time.Time) {
	r := e.hover
	if r == nil || r.broken.Load() {
		e.hovers.waiting = nil
		return
	}
	var ready []module.Action
	e.hovers.waiting = slices.DeleteFunc(e.hovers.waiting, func(w hoverWait) bool {
		if now.Before(w.due) {
			return false
		}
		ready = append(ready, w.act)
		return true
	})
	e.runHover(r, e.hoverRegion, ready...)
}
