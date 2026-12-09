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

type unitKey struct {
	side, idx int
	region    string
}

type slotStamp struct {
	state uint8
	at    time.Time
}

// pointerState tracks per-unit (slot + region) HOVER and PRESS bits and when
// each unit's state last changed, feeding Ctx.state and Ctx.since for effects.
type pointerState struct {
	hoverHit tui.Hit
	hovering bool
	pressHit tui.Hit
	pressing bool
	changed  map[unitKey]slotStamp
}

func isPressButton(btn vaxis.MouseButton) bool {
	return btn == vaxis.MouseLeftButton || btn == vaxis.MouseRightButton || btn == vaxis.MouseMiddleButton
}

func hitKey(h tui.Hit) unitKey { return unitKey{h.Side, h.Index, h.Region} }

func (p *pointerState) bits(k unitKey) uint8 {
	var s uint8
	if p.hovering && hitKey(p.hoverHit) == k {
		s |= effects.Hover
	}
	if p.pressing && hitKey(p.pressHit) == k {
		s |= effects.Press
	}
	return s
}

func (p *pointerState) record(k unitKey, now time.Time) bool {
	s := p.bits(k)
	if p.changed == nil {
		p.changed = map[unitKey]slotStamp{}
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
	var touched []unitKey
	if p.hovering {
		touched = append(touched, hitKey(p.hoverHit))
	}
	if p.pressing {
		touched = append(touched, hitKey(p.pressHit))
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
// whether any unit's effect state bits changed.
func (p *pointerState) onMouse(ev vaxis.Mouse, hit tui.Hit, ok bool, now time.Time) bool {
	var touched []unitKey
	if p.hovering {
		touched = append(touched, hitKey(p.hoverHit))
	}
	if p.pressing {
		touched = append(touched, hitKey(p.pressHit))
	}
	if ok {
		touched = append(touched, hitKey(hit))
	}

	p.hoverHit, p.hovering = hit, ok
	if p.pressing && (!ok || hitKey(hit) != hitKey(p.pressHit)) {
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

// stateFor returns the HOVER/PRESS bitmask and c.since duration for one unit.
// Trigger effects count from triggerStart; other effects count from whichever
// happened more recently: this unit's state changing or triggerStart.
func (p *pointerState) stateFor(side, idx int, region string, triggerStart time.Time, isTrigger bool, now time.Time) (uint8, time.Duration) {
	k := unitKey{side, idx, region}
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
