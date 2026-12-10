// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"math"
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

type easeState struct {
	hover  float64
	press  float64
	lastAt time.Time
}

const easeEps = 1.0 / 512.0

// pointerState tracks per-unit (slot + region) HOVER and PRESS bits, timestamps,
// and asymmetric half-life eased hover/press floats (0..1) for shaders.
type pointerState struct {
	hoverHit tui.Hit
	hovering bool
	pressHit tui.Hit
	pressing bool
	changed  map[unitKey]slotStamp
	eased    map[unitKey]*easeState

	hoverInMs  float64
	hoverOutMs float64
	pressMs    float64
}

func (p *pointerState) configure(hoverInMs, hoverOutMs, pressMs int) {
	p.hoverInMs = float64(max(hoverInMs, 0))
	p.hoverOutMs = float64(max(hoverOutMs, 0))
	p.pressMs = float64(max(pressMs, 0))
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

func (p *pointerState) ensureEase(k unitKey, now time.Time) {
	if p.eased == nil {
		p.eased = map[unitKey]*easeState{}
	}
	if _, ok := p.eased[k]; !ok {
		p.eased[k] = &easeState{lastAt: now}
	}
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
	p.ensureEase(k, now)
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

func stepHalfLife(cur, target, dtMs, halfMs float64) (float64, bool) {
	if halfMs <= 0 {
		return target, false
	}
	if math.Abs(target-cur) <= easeEps {
		return target, false
	}
	next := target + (cur-target)*math.Exp2(-dtMs/halfMs)
	if math.Abs(target-next) <= easeEps {
		return target, false
	}
	return next, true
}

// step advances all active unit hover/press easings to now and reports whether
// any unit is still moving (so the bar keeps the 60Hz ticker only while settling).
func (p *pointerState) step(now time.Time) bool {
	if len(p.eased) == 0 {
		return false
	}
	anyMoving := false
	for k, st := range p.eased {
		dtMs := max(0.0, float64(now.Sub(st.lastAt))/float64(time.Millisecond))
		st.lastAt = now

		b := p.bits(k)
		hTarget := 0.0
		if b&effects.Hover != 0 {
			hTarget = 1.0
		}
		pTarget := 0.0
		if b&effects.Press != 0 {
			pTarget = 1.0
		}

		hHalf := p.hoverOutMs
		if hTarget > st.hover {
			hHalf = p.hoverInMs
		}
		var hMoving, pMoving bool
		st.hover, hMoving = stepHalfLife(st.hover, hTarget, dtMs, hHalf)
		st.press, pMoving = stepHalfLife(st.press, pTarget, dtMs, p.pressMs)

		if hMoving || pMoving {
			anyMoving = true
		} else if st.hover == 0 && st.press == 0 && b == 0 {
			delete(p.eased, k)
		}
	}
	return anyMoving
}

// easeFor returns the current CPU-eased hover and press values (0..1) for one unit.
func (p *pointerState) easeFor(side, idx int, region string) (hover, press float32) {
	k := unitKey{side, idx, region}
	if st, ok := p.eased[k]; ok {
		return float32(st.hover), float32(st.press)
	}
	b := p.bits(k)
	if b&effects.Hover != 0 {
		hover = 1
	}
	if b&effects.Press != 0 {
		press = 1
	}
	return hover, press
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
