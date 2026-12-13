// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"math"
	"time"

	"go.rockorager.dev/vaxis"
)

// scrollOut is one axis of a scroll as the bindings take it.
type scrollOut struct {
	btn string
	// steps is the distance in steps for smooth verbs, 0 with smooth off
	steps float64
	// whole is the steps completed, for everything else
	whole int
}

// scrollAxis builds up the fraction of a step not handed out as a whole one.
type scrollAxis struct{ part float64 }

func (a *scrollAxis) add(d float64) int {
	if d == 0 {
		return 0
	}
	if (d > 0) != (a.part > 0) {
		a.part = 0
	}
	a.part += d
	// five fifths can sum to 0.999...
	whole := int(a.part + math.Copysign(1e-9, a.part))
	a.part -= float64(whole)
	return whole
}

// scrolls turns kitty's detailed scroll reports into steps: 120 units of a
// wheel, or step logical pixels of a touchpad.
type scrolls struct {
	smooth   bool
	step     float64
	momentum bool
	accel    float64
	x, y     scrollAxis
	target   clickTarget
	speed    scrollSpeed
}

// scrollSpeed is how fast a touchpad gesture moves, over its last few
// reports: kitty's times are whole milliseconds and come every 8 or so.
type scrollSpeed struct {
	t    [4]time.Duration
	d    [4]float64
	n, i int
}

// speedWindow drops reports this far apart: the fingers stopped
const speedWindow = 100 * time.Millisecond

func (s *scrollSpeed) reset() { *s = scrollSpeed{} }

// add takes one report's distance in logical px and returns px/s, 0 until
// there is enough to tell.
func (s *scrollSpeed) add(t time.Duration, d float64) float64 {
	if s.n > 0 && t-s.t[(s.i+3)%4] > speedWindow {
		s.reset()
	}
	s.t[s.i], s.d[s.i] = t, d
	s.i = (s.i + 1) % 4
	s.n = min(s.n+1, 4)
	if s.n < 2 {
		return 0
	}
	oldest := (s.i + 4 - s.n) % 4
	span := t - s.t[oldest]
	if span < 4*time.Millisecond {
		return 0
	}
	var dist float64
	for k := 1; k < s.n; k++ {
		dist += s.d[(oldest+k)%4]
	}
	return dist / span.Seconds()
}

// accelGain is 1 + strength*(speed/1000)^1.5: slow scrolling stays 1:1 and
// flicks go further, the shape macOS touchpads were measured to have.
func accelGain(strength, pxPerSec float64) float64 {
	if strength <= 0 || pxPerSec <= 0 {
		return 1
	}
	return 1 + strength*math.Pow(pxPerSec/1000, 1.5)
}

// feed returns up to one output per axis. scale is the output scale: kitty
// reports pixels of the framebuffer.
func (s *scrolls) feed(ev vaxis.Scroll, t clickTarget, scale float64) []scrollOut {
	if ev.Momentum && !s.momentum {
		return nil
	}
	if t != s.target || ev.Phase == vaxis.ScrollPhaseBegan {
		s.x, s.y, s.target = scrollAxis{}, scrollAxis{}, t
		s.speed.reset()
	}
	var per float64
	gain := 1.0
	switch ev.Unit {
	case vaxis.ScrollUnitWheel:
		per = 120
	case vaxis.ScrollUnitPixel:
		if scale <= 0 {
			scale = 1
		}
		per = s.step * scale
		if s.accel > 0 && ev.Source == vaxis.ScrollSourceFinger {
			d := math.Hypot(float64(ev.DX), float64(ev.DY)) / scale
			gain = accelGain(s.accel, s.speed.add(ev.Time, d))
		}
	default:
		return nil
	}
	var out []scrollOut
	axis := func(a *scrollAxis, d int, neg, pos string) {
		if d == 0 {
			return
		}
		steps := float64(d) / per * gain
		whole := a.add(steps)
		o := scrollOut{btn: pos, whole: whole}
		if steps < 0 {
			o.btn = neg
		}
		if o.whole < 0 {
			o.whole = -o.whole
		}
		if s.smooth {
			o.steps = math.Abs(steps)
		}
		if o.steps > 0 || o.whole > 0 {
			out = append(out, o)
		}
	}
	axis(&s.y, ev.DY, "scroll-up", "scroll-down")
	axis(&s.x, ev.DX, "scroll-left", "scroll-right")
	return out
}
