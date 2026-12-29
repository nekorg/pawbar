// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package core

import (
	"image"

	"github.com/nekorg/pawbar/internal/module"
)

// Click runs a slot's bindings for key: a button, or a double- or triple-
// one. The caller decides when a click is a click.
func (e *Engine) Click(side Side, idx int, region, key string, x, y int) {
	r := e.runnerAt(side, idx)
	if r == nil || r.broken.Load() {
		return
	}
	acts := r.in().On[key]
	if _, ok := menuAction(r.in().Def, acts); ok {
		e.hovers.menuKey = key
	}
	e.runActions(r, acts, module.VerbArgs{Button: key, Region: region, XPixel: x, YPixel: y, Module: e.box(r, region)})
}

// SlotBinds reports whether the slot has bindings for key.
func (e *Engine) SlotBinds(side Side, idx int, key string) bool {
	r := e.runnerAt(side, idx)
	if r == nil || r.broken.Load() {
		return false
	}
	return len(r.in().On[key]) > 0
}

// scrollAmount is scrolling one way not handed to a runner yet. steps is
// for smooth verbs and 0 when the scroll goes to them as whole steps.
type scrollAmount struct {
	steps  float64
	whole  int
	region string
	col    int
	x, y   int
	box    image.Rectangle
}

// Scroll runs a slot's scroll bindings. steps is the distance in steps for
// smooth verbs, 0 when smooth scrolling is off; whole is the whole steps
// completed, for everything else.
func (e *Engine) Scroll(side Side, idx int, region, btn string, col, x, y int, steps float64, whole int) {
	r := e.runnerAt(side, idx)
	if r == nil || r.broken.Load() {
		return
	}
	e.scroll(r, btn, region, col, x, y, steps, whole)
}

// scroll queues on the runner and posts one job for however much arrives
// before it runs: a touchpad reports faster than a busy module takes it.
func (e *Engine) scroll(r *runner, btn, region string, col, x, y int, steps float64, whole int) {
	if steps == 0 && whole == 0 {
		return
	}
	box := e.box(r, region)
	r.scrollMu.Lock()
	if r.scrollQueued == nil {
		r.scrollQueued = map[string]scrollAmount{}
	}
	a := r.scrollQueued[btn]
	a.steps += steps
	a.whole += whole
	a.region, a.col, a.x, a.y, a.box = region, col, x, y, box
	r.scrollQueued[btn] = a
	posted := r.scrollPosted
	r.scrollPosted = true
	r.scrollMu.Unlock()
	if posted {
		return
	}
	r.post(func() {
		r.scrollMu.Lock()
		q := r.scrollQueued
		r.scrollQueued, r.scrollPosted = nil, false
		r.scrollMu.Unlock()
		for btn, a := range q {
			e.runScroll(r, btn, a)
		}
	})
}

// runScroll runs on the runner goroutine.
func (e *Engine) runScroll(r *runner, btn string, a scrollAmount) {
	region := a.region
	acts := r.in().On[btn]
	for _, act := range acts {
		if a.steps > 0 && act.Verb != "" && smoothVerb(r.in().Def, act.Verb) {
			e.runVerb(r, act, module.VerbArgs{Args: act.Args, Button: btn, Region: region, XPixel: a.x, YPixel: a.y, Steps: a.steps, Module: a.box, Align: act.Align})
			continue
		}
		for range a.whole {
			e.runAction(r, act, module.VerbArgs{Button: btn, Region: region, XPixel: a.x, YPixel: a.y, Module: a.box})
		}
	}
	if r.hooks.Mouse != nil {
		m := module.Mouse{Button: btn, Kind: "press", Region: region, Col: a.col, XPixel: a.x, YPixel: a.y, Module: a.box}
		for range a.whole {
			r.hooks.Mouse(r.ctx, m)
		}
	}
}

func smoothVerb(def module.Def, name string) bool { return verbDef(def, name).Smooth }

func verbDef(def module.Def, name string) module.VerbDef {
	for _, v := range def.Verbs {
		if v.Name == name {
			return v
		}
	}
	return module.VerbDef{}
}
