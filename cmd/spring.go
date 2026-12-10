// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"math"
	"time"
)

type springKey struct {
	groupID int
	side    int
	idx     int
	isHover bool
}

type rectSpring struct {
	pos    [4]float64
	vel    [4]float64
	lastAt time.Time
	active bool
}

const (
	springMaxSubstep = 0.004 // 4ms substeps keep semi-implicit euler unconditionally stable
	springMaxDt      = 0.05  // clamp wake/stall jumps to 50ms
	springPosEps     = 0.25
	springVelEps     = 0.5
)

// springPool animates 4-edge pixel rects (active_rect / hover_rect) with a
// configurable 2nd-order damped harmonic oscillator per container.
type springPool struct {
	stiffness float64
	damping   float64
	items     map[springKey]*rectSpring
}

func (p *springPool) configure(stiffness, damping float64) {
	if stiffness <= 0 {
		stiffness = 260
	}
	if damping <= 0 {
		damping = 2 * math.Sqrt(stiffness)
	}
	p.stiffness = stiffness
	p.damping = damping
}

func (p *springPool) reset() {
	p.items = nil
}

// step advances the spring for k toward target and returns its current pixel rect.
// When hasTarget is false and holdLast is true, the last settled/current rect is
// returned without moving (so hover indicators can fade out in place).
func (p *springPool) step(k springKey, target [4]int, hasTarget, holdLast bool, now time.Time) (rect [4]int, has, moving bool) {
	if p.items == nil {
		p.items = map[springKey]*rectSpring{}
	}
	s := p.items[k]
	if !hasTarget {
		if s != nil && s.active && holdLast {
			return roundRect(s.pos), true, false
		}
		delete(p.items, k)
		return [4]int{}, false, false
	}
	if s == nil || !s.active {
		s = &rectSpring{
			pos:    [4]float64{float64(target[0]), float64(target[1]), float64(target[2]), float64(target[3])},
			lastAt: now,
			active: true,
		}
		p.items[k] = s
		return target, true, false
	}

	dt := now.Sub(s.lastAt).Seconds()
	s.lastAt = now
	if dt < 0 {
		dt = 0
	}
	if dt > springMaxDt {
		dt = springMaxDt
	}

	kStiff := p.stiffness
	cDamp := p.damping
	if kStiff <= 0 {
		kStiff = 260
	}
	if cDamp <= 0 {
		cDamp = 2 * math.Sqrt(kStiff)
	}

	tgt := [4]float64{float64(target[0]), float64(target[1]), float64(target[2]), float64(target[3])}
	rem := dt
	for rem > 0 {
		stepDt := min(rem, springMaxSubstep)
		rem -= stepDt
		for i := range 4 {
			acc := -kStiff*(s.pos[i]-tgt[i]) - cDamp*s.vel[i]
			s.vel[i] += acc * stepDt
			s.pos[i] += s.vel[i] * stepDt
		}
	}

	settled := true
	for i := range 4 {
		if math.Abs(s.pos[i]-tgt[i]) > springPosEps || math.Abs(s.vel[i]) > springVelEps {
			settled = false
			break
		}
	}
	if settled {
		s.pos = tgt
		s.vel = [4]float64{}
		return target, true, false
	}
	return roundRect(s.pos), true, true
}

func roundRect(r [4]float64) [4]int {
	return [4]int{
		int(math.Round(r[0])),
		int(math.Round(r[1])),
		int(math.Round(r[2])),
		int(math.Round(r[3])),
	}
}
