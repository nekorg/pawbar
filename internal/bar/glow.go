package bar

import "time"

const glowDuration = 120 * time.Millisecond

// glowState is where the underline is: content pixels, x1 exclusive, and how
// lit it is.
type glowState struct {
	x0, x1, a float64
}

// glowAnim eases the hover underline between targets. the bar animates it
// itself, so kitty only draws when pawbar does.
type glowAnim struct {
	from, to glowState
	start    time.Time
}

func (g *glowAnim) at(now time.Time) glowState {
	t := float64(now.Sub(g.start)) / float64(glowDuration)
	if t >= 1 || g.start.IsZero() {
		return g.to
	}
	if t < 0 {
		t = 0
	}
	e := 1 - (1-t)*(1-t)*(1-t)
	lerp := func(a, b float64) float64 { return a + (b-a)*e }
	return glowState{lerp(g.from.x0, g.to.x0), lerp(g.from.x1, g.to.x1), lerp(g.from.a, g.to.a)}
}

// Show moves the underline to [x0, x1). From nothing it fades in in place,
// from another module it slides over.
func (g *glowAnim) Show(x0, x1 int, now time.Time) {
	to := glowState{float64(x0), float64(x1), 1}
	if to == g.to {
		return
	}
	cur := g.at(now)
	if cur.a == 0 {
		cur = glowState{to.x0, to.x1, 0}
	}
	g.from, g.to, g.start = cur, to, now
}

// Hide fades the underline out where it is.
func (g *glowAnim) Hide(now time.Time) {
	if g.to.a == 0 {
		return
	}
	cur := g.at(now)
	g.from, g.to, g.start = cur, glowState{cur.x0, cur.x1, 0}, now
}

// Moving reports whether frames are still needed to finish the animation.
func (g *glowAnim) Moving(now time.Time) bool {
	return !g.start.IsZero() && now.Sub(g.start) < glowDuration
}

// At is where the underline is at now: content pixels, x1 exclusive, and
// how lit it is, 0 to 1.
func (g *glowAnim) At(now time.Time) (x0, x1, a float64) {
	s := g.at(now)
	return s.x0, s.x1, s.a
}
