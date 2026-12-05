// Package glow animates pawbar's hover effect: a soft underline under the
// clickable module the pointer is on, the glow effect in internal/effects.
// The bar animates the fade and the slide between modules itself, so kitty
// only draws when pawbar does.
package glow

import "time"

const duration = 120 * time.Millisecond

// state is where the underline is: content pixels, x1 exclusive, and how
// lit it is.
type state struct {
	x0, x1, a float64
}

// Anim eases the underline between targets.
type Anim struct {
	from, to state
	start    time.Time
}

func (g *Anim) at(now time.Time) state {
	t := float64(now.Sub(g.start)) / float64(duration)
	if t >= 1 || g.start.IsZero() {
		return g.to
	}
	if t < 0 {
		t = 0
	}
	e := 1 - (1-t)*(1-t)*(1-t)
	lerp := func(a, b float64) float64 { return a + (b-a)*e }
	return state{lerp(g.from.x0, g.to.x0), lerp(g.from.x1, g.to.x1), lerp(g.from.a, g.to.a)}
}

// Show moves the underline to [x0, x1). From nothing it fades in in place,
// from another module it slides over.
func (g *Anim) Show(x0, x1 int, now time.Time) {
	to := state{float64(x0), float64(x1), 1}
	if to == g.to {
		return
	}
	cur := g.at(now)
	if cur.a == 0 {
		cur = state{to.x0, to.x1, 0}
	}
	g.from, g.to, g.start = cur, to, now
}

// Hide fades the underline out where it is.
func (g *Anim) Hide(now time.Time) {
	if g.to.a == 0 {
		return
	}
	cur := g.at(now)
	g.from, g.to, g.start = cur, state{cur.x0, cur.x1, 0}, now
}

// Moving reports whether frames are still needed to finish the animation.
func (g *Anim) Moving(now time.Time) bool {
	return !g.start.IsZero() && now.Sub(g.start) < duration
}

// At is where the underline is at now: content pixels, x1 exclusive, and
// how lit it is, 0 to 1.
func (g *Anim) At(now time.Time) (x0, x1, a float64) {
	s := g.at(now)
	return s.x0, s.x1, s.a
}
