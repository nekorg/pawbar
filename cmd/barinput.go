// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"math"
	"strings"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/core"
	"github.com/nekorg/pawbar/internal/tui"
	"go.rockorager.dev/vaxis"
)

func isScrollName(btn string) bool { return strings.HasPrefix(btn, "scroll-") }

func (l *barLoop) configureInput(s config.BarSettings) {
	l.clicks.interval = clickInterval()
	l.scrolls.smooth = s.Scroll.Smooth
	l.scrolls.step = s.Scroll.Step
	l.scrolls.momentum = s.Scroll.Momentum
	l.scrolls.accel = s.Scroll.Acceleration
}

// warnMultiClicks says so when kitty cannot count clicks and the config
// wants it to.
func (l *barLoop) warnMultiClicks() {
	if l.detailed >= 0 {
		return
	}
	if names := l.cfg.MultiClickBindings(); len(names) > 0 {
		l.log.Warn().Msgf("double and triple click bindings on %s never fire: this kitty does not count clicks, that needs kitty 1.0",
			strings.Join(names, ", "))
	}
}

// clickTarget is what takes btn where the pointer is: the slot when it
// handles the button, else the innermost group binding it.
func (l *barLoop) clickTarget(hit tui.Hit, ok bool, groups []int, btn string) (clickTarget, clickBinds) {
	if ok {
		side, idx := core.Side(hit.Side), hit.Index
		b := clickBinds{
			double: l.engine.SlotBinds(side, idx, "double-"+btn),
			triple: l.engine.SlotBinds(side, idx, "triple-"+btn),
		}
		if b.multi() || l.engine.SlotHandlesButton(side, idx, btn) {
			return clickTarget{slot: true, side: hit.Side, idx: hit.Index, region: hit.Region}, b
		}
	}
	for i := len(groups) - 1; i >= 0; i-- {
		g := l.cfg.GroupByID(groups[i])
		if g == nil {
			continue
		}
		b := clickBinds{double: len(g.On["double-"+btn]) > 0, triple: len(g.On["triple-"+btn]) > 0}
		if b.multi() || len(g.On[btn]) > 0 {
			return clickTarget{group: g.ID}, b
		}
	}
	return clickTarget{}, clickBinds{}
}

// runClicks runs the bindings and reports whether a drawer moved.
func (l *barLoop) runClicks(fires []clickFire) bool {
	moved := false
	for _, f := range fires {
		t := f.target
		switch {
		case t.slot:
			l.engine.Click(core.Side(t.side), t.idx, t.region, f.key, f.x, f.y)
		case t.group != 0:
			g := l.cfg.GroupByID(t.group)
			if g == nil {
				continue
			}
			core.RunGroupActions(g.On[f.key], l.log, func() {
				if l.lay.SetDrawerOpen(g.ID, !l.lay.DrawerOpen(g.ID)) {
					moved = true
				}
			})
		}
	}
	return moved
}

// hitAt resolves a pointer position like a click does, to half a cell.
func (l *barLoop) hitAt(col, row, xPixel int) (tui.Hit, bool, []int) {
	leftHalf := true
	if sz := l.vx.Size(); sz.XPixel > 0 && sz.Cols > 0 {
		rem := (xPixel * sz.Cols) % sz.XPixel
		leftHalf = rem*2 < sz.XPixel
	}
	hit, ok := l.lay.HitAtRow(col, row, leftHalf)
	colGroup := l.lay.GroupAtRow(col, row)
	if colGroup == 0 && ok {
		colGroup = hit.Group
	}
	return hit, ok, l.lay.GroupAncestors(colGroup)
}

// padPx is the padding applyBarSpacing put above and below the cells, in
// device pixels
func (l *barLoop) padPx() int {
	if l.lastVertPad <= 0 {
		return 0
	}
	return int(math.Round(l.lastVertPad / 0.75 * l.b.mon.Scale()))
}

// intoPadBand puts a report from that padding on the nearest row. kitty
// counts the padding as outside the terminal, so a click on the screen edge
// read as off the bar. it sends no motion from there at all.
func intoPadBand(sz vaxis.Resize, pad, xPx int, row, yPx *int) bool {
	if pad <= 0 || sz.Rows <= 0 || sz.YPixel <= 0 || xPx < 0 || xPx >= sz.XPixel {
		return false
	}
	// a pixel of slack for kitty rounding the padding differently
	pad++
	switch {
	case *yPx < 0 && *yPx >= -pad:
		*row, *yPx = 0, 0
	case *yPx >= sz.YPixel && *yPx < sz.YPixel+pad:
		*row, *yPx = sz.Rows-1, sz.YPixel-1
	default:
		return false
	}
	return true
}

// scroll handles kitty's detailed scroll reports; without them a wheel
// click arrives as a press and goes through mouse.
func (l *barLoop) scroll(ev vaxis.Scroll) {
	if ev.Outside && intoPadBand(l.vx.Size(), l.padPx(), ev.XPixel, &ev.Row, &ev.YPixel) {
		ev.Outside = false
	}
	if ev.Outside {
		return
	}
	l.tooltips.hide()
	l.tipAt.arm(l.tooltips.nextDeadline())
	hit, ok, groups := l.hitAt(ev.Col, ev.Row, ev.XPixel)
	var t clickTarget
	if ok {
		t = clickTarget{slot: true, side: hit.Side, idx: hit.Index, region: hit.Region}
	} else if len(groups) > 0 {
		t = clickTarget{group: groups[len(groups)-1]}
	}
	moved := false
	for _, o := range l.scrolls.feed(ev, t, l.b.mon.Scale()) {
		side, idx := core.Side(hit.Side), hit.Index
		if ok && l.engine.SlotHandlesButton(side, idx, o.btn) {
			l.engine.Scroll(side, idx, hit.Region, o.btn, ev.Col, ev.XPixel, ev.YPixel, o.steps, o.whole)
			continue
		}
		if o.whole == 0 {
			continue
		}
		for i := len(groups) - 1; i >= 0; i-- {
			g := l.cfg.GroupByID(groups[i])
			if g == nil || len(g.On[o.btn]) == 0 {
				continue
			}
			for range o.whole {
				core.RunGroupActions(g.On[o.btn], l.log, func() {
					if l.lay.SetDrawerOpen(g.ID, !l.lay.DrawerOpen(g.ID)) {
						moved = true
					}
				})
			}
			break
		}
	}
	if moved {
		l.render()
	}
}
