// Package glow is pawbar's hover effect: a soft underline under the
// clickable module the pointer is on, drawn by a kitty custom shader. The
// bar tells the shader where the module is through a vaxis data strip, and
// animates the fade and the slide between modules itself, so kitty only
// draws when pawbar does.
package glow

import (
	"embed"
	"time"

	"github.com/nekorg/katnip/shader"
	"go.rockorager.dev/vaxis"
)

//go:embed glow.slang
var files embed.FS

const (
	// Event turns the glow on for one panel, see katnip.Kitty.ShaderEvent.
	Event = "pawbar-glow"
	// Env is set on a bar's environment when its kitty loaded the glow.
	Env = "PAWBAR_SHADERS"

	fieldBytes = 5
	duration   = 120 * time.Millisecond
)

// Install writes the pipeline into dir and returns the kitty option that
// loads it.
func Install(dir string) (string, error) {
	return shader.Install(dir, shader.Pipeline{
		Files:  files,
		Groups: []shader.Group{{On: Event, Shaders: []string{"glow.slang"}}},
	})
}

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

// Painter keeps the strip the shader reads.
type Painter struct {
	vx    *vaxis.Vaxis
	strip *vaxis.DataStrip
	enc   *shader.Encoder
}

func NewPainter(vx *vaxis.Vaxis) *Painter { return &Painter{vx: vx} }

// Draw places the strip for this frame with the animation at now. Call it
// every frame before Render: like any vaxis graphic, a frame that does not
// draw it deletes it.
func (p *Painter) Draw(g *Anim, now time.Time) {
	w := p.vx.Size().XPixel
	if w <= 0 {
		return
	}
	if p.strip == nil || len(p.strip.Pixels()) != w*3 {
		if p.strip != nil {
			p.strip.Destroy()
			p.strip = nil
		}
		s, err := p.vx.NewDataStrip(w)
		if err != nil {
			return
		}
		enc, err := shader.NewEncoder(s.Pixels(), fieldBytes)
		if err != nil {
			s.Destroy()
			return
		}
		p.strip, p.enc = s, enc
	}
	st := g.at(now)
	f := p.enc.Fields()
	shader.PutU16(f[0:], clampU16(st.x0))
	shader.PutU16(f[2:], clampU16(st.x1))
	f[4] = byte(min(max(st.a*255+0.5, 0), 255))
	p.enc.Seal()
	p.strip.Draw(0, 0)
}

func clampU16(v float64) uint16 {
	return uint16(min(max(v+0.5, 0), 0xffff))
}
