// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menu

import (
	"math"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/modules/mpris/player"
)

func TestDrag(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: tick at %v, want %v", what, got, want)
		}
	}
	d := &drag{x: 0.5}
	near("grabbed", d.at(), 0.5)
	d.move(0.6, 1)
	near("on the bar it's under the pointer", d.at(), 0.6)
	d.move(0.6, 20)
	near("pulling away alone moves nothing", d.at(), 0.6)
	d.move(0.7, 20)
	near("a tenth of the speed", d.at(), 0.61)
	d.move(0.7, 0)
	near("nor does coming back", d.at(), 0.61)
	d.move(0.8, 0)
	near("full speed again", d.at(), 0.71)
	d.move(3, 0)
	near("not past the end", d.at(), 1)
	if got := d.pos(time.Hour); got != time.Hour {
		t.Errorf("the end is %v, want 1h", got)
	}
	d.move(-3, 0)
	near("nor the start", d.at(), 0)
	d = &drag{x: 0.5}
	d.move(0.6, -20)
	near("up is as good as down", d.at(), 0.51)
}

func TestShape(t *testing.T) {
	const w, ch = 576, 40
	s := shape(w, ch, 0.5, -1, 0, 0)
	if s.fillH != 6 || s.trackH != 4 || !s.tick.Empty() || s.fill.Y != 288 || s.track.X != 288 {
		t.Errorf("at rest it's the thin line: %+v", s)
	}
	for _, over := range []float64{0, 0.1, 0.5, 1} {
		for _, held := range []float64{0, 1} {
			for _, done := range []float64{0, 0.001, 0.5, 0.999, 1} {
				for _, ptr := range []int{-1, 0, 100, 288, 400, w} {
					s := shape(w, ch, done, ptr, over, held)
					if s.tick.Min.X < 0 || s.tick.Max.X > w || s.tick.Min.Y < 0 || s.tick.Max.Y > ch {
						t.Errorf("tick %v leaves the row", s.tick)
					}
					if !s.tick.Empty() && (s.fill.Y >= s.tick.Min.X || s.ghost.X <= s.tick.Max.X) {
						t.Errorf("no gap around the tick: %+v", s)
					}
					if s.ghost.Y != s.track.X || s.ghost.Y < s.ghost.X && s.ghost.Y != w || s.track.Y != w {
						t.Errorf("done %v ptr %d: pieces don't meet: %+v", done, ptr, s)
					}
				}
			}
		}
	}
}

func TestEase(t *testing.T) {
	t0 := time.Unix(1000, 0)
	var e ease
	if v, moving := e.at(t0); v != 0 || moving {
		t.Errorf("starts at %v, moving %v", v, moving)
	}
	e.aim(1, t0)
	half, moving := e.at(t0.Add(easing / 2))
	if half <= 0 || half >= 1 || !moving {
		t.Errorf("halfway at %v, moving %v", half, moving)
	}
	e.aim(0, t0.Add(easing/2))
	if v, _ := e.at(t0.Add(easing / 2)); v != half {
		t.Errorf("turning round jumps from %v to %v", half, v)
	}
	if v, moving := e.at(t0.Add(2 * easing)); v != 0 || moving {
		t.Errorf("ends at %v, moving %v", v, moving)
	}
}

func TestDragLetsGo(t *testing.T) {
	p := player.Player{ID: ":1.1", Track: "/a", CanSeek: true, Length: time.Minute}
	next, stuck := p, p
	next.Track = "/b"
	stuck.CanSeek = false
	for what, now := range map[string]player.Player{"another track": next, "can't seek": stuck, "gone": {}} {
		b := newSeekBar()
		b.drag = &drag{id: p.ID, track: p.Track}
		if b.check(p); b.drag == nil {
			t.Fatal("dropped for nothing")
		}
		if b.check(now); b.drag != nil {
			t.Errorf("%s: still held", what)
		}
	}
}
