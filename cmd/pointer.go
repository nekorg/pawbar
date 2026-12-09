// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"time"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/tui"
	"go.rockorager.dev/vaxis"
)

type slotKey struct {
	side, idx int
}

type slotStamp struct {
	state uint8
	at    time.Time
}

// pointerState tracks per-slot HOVER and PRESS bits and when each slot's
// state last changed, feeding Ctx.state and Ctx.since for shader effects.
type pointerState struct {
	hoverHit tui.Hit
	hovering bool
	pressHit tui.Hit
	pressing bool
	changed  map[slotKey]slotStamp
}

func isPressButton(btn vaxis.MouseButton) bool {
	return btn == vaxis.MouseLeftButton || btn == vaxis.MouseRightButton || btn == vaxis.MouseMiddleButton
}

func (p *pointerState) bits(k slotKey) uint8 {
	var s uint8
	if p.hovering && p.hoverHit.Side == k.side && p.hoverHit.Index == k.idx {
		s |= effects.Hover
	}
	if p.pressing && p.pressHit.Side == k.side && p.pressHit.Index == k.idx {
		s |= effects.Press
	}
	return s
}

func (p *pointerState) record(k slotKey, now time.Time) bool {
	s := p.bits(k)
	if p.changed == nil {
		p.changed = map[slotKey]slotStamp{}
	}
	prev, ok := p.changed[k]
	if ok && prev.state == s {
		return false
	}
	p.changed[k] = slotStamp{state: s, at: now}
	return true
}

// onLeave clears hover and press when the pointer leaves the bar.
func (p *pointerState) onLeave(now time.Time) bool {
	if !p.hovering && !p.pressing {
		return false
	}
	var touched []slotKey
	if p.hovering {
		touched = append(touched, slotKey{p.hoverHit.Side, p.hoverHit.Index})
	}
	if p.pressing {
		touched = append(touched, slotKey{p.pressHit.Side, p.pressHit.Index})
	}
	p.hovering = false
	p.pressing = false
	changed := false
	for _, k := range touched {
		if p.record(k, now) {
			changed = true
		}
	}
	return changed
}

// onMouse updates hover and press from one terminal mouse event and reports
// whether any slot's effect state bits changed.
func (p *pointerState) onMouse(ev vaxis.Mouse, hit tui.Hit, ok bool, now time.Time) bool {
	var touched []slotKey
	if p.hovering {
		touched = append(touched, slotKey{p.hoverHit.Side, p.hoverHit.Index})
	}
	if p.pressing {
		touched = append(touched, slotKey{p.pressHit.Side, p.pressHit.Index})
	}
	if ok {
		touched = append(touched, slotKey{hit.Side, hit.Index})
	}

	p.hoverHit, p.hovering = hit, ok
	if p.pressing && (!ok || hit.Side != p.pressHit.Side || hit.Index != p.pressHit.Index) {
		p.pressing = false
	}
	switch ev.EventType {
	case vaxis.EventPress:
		if ok && isPressButton(ev.Button) {
			p.pressHit, p.pressing = hit, true
		}
	case vaxis.EventRelease:
		p.pressing = false
	}

	changed := false
	for _, k := range touched {
		if p.record(k, now) {
			changed = true
		}
	}
	return changed
}

// stateFor returns the HOVER/PRESS bitmask and c.since duration for one slot.
// Trigger effects count from triggerStart; other effects count from whichever
// happened more recently: this slot's state changing or triggerStart.
func (p *pointerState) stateFor(side, idx int, triggerStart time.Time, isTrigger bool, now time.Time) (uint8, time.Duration) {
	k := slotKey{side, idx}
	state := p.bits(k)
	if isTrigger {
		if triggerStart.IsZero() {
			return state, 0
		}
		return state, max(0, now.Sub(triggerStart))
	}
	origin := triggerStart
	if st, ok := p.changed[k]; ok && st.at.After(origin) {
		origin = st.at
	}
	if origin.IsZero() {
		return state, 0
	}
	return state, max(0, now.Sub(origin))
}
