package menus

import (
	"time"

	"github.com/nekorg/pawbar/internal/effects"
)

// Glow is where theme.menus' glow sits on the panel, in pixels, Y1 and X1
// exclusive.
type Glow struct {
	X0, X1, Y0, Y1 int
	Press          bool
	// Since is how long it has sat here, for its fade in
	Since time.Duration
}

// DrawThemeEffects draws theme.menus.effects over the whole panel and the
// glow at g, nil for none. It reports whether a frame tick is needed.
func (s *Session) DrawThemeEffects(g *Glow) bool {
	theme := s.Theme()
	if s.fx == nil || len(theme.Effects) == 0 {
		s.SetBackdrop(false, 1.0)
		s.SetTick(false)
		return s.DrawEffects(nil)
	}
	sz := s.Vx().Size()
	if sz.XPixel <= 0 || sz.YPixel <= 0 {
		s.SetTick(false)
		return false
	}
	if s.fxc == nil || s.fxc.Set() != s.fx {
		s.fxc = effects.NewInstances(s.fx)
	}

	var entries []effects.Entry
	var glow *effects.Entry
	moving, anim, hasBg := false, false, false
	for i := range theme.Effects {
		me := &theme.Effects[i]
		if me.Off || (me.Name == "glow" && g == nil) {
			continue
		}
		inst, _, ok := s.fxc.Get("", me.Name)
		if !ok {
			continue
		}
		p := inst.Params
		applyMenuEffectParams(p, me.Params)
		d := p.Decl()
		if st := d.EffectiveStage(); st == effects.StageBg || st == effects.StageBgPost {
			hasBg = true
		}
		moving = moving || s.fx.NeedsFrames(d)
		anim = anim || d.Animated
		if me.Name != "glow" {
			entries = append(entries, effects.Entry{X0: 0, X1: sz.XPixel, ClipID: 1, Params: p})
			continue
		}
		glow = &effects.Entry{
			X0: g.X0, X1: g.X1, Y0: g.Y0, Y1: g.Y1,
			State: effects.Hover, Since: g.Since,
			ClipID: 1, Params: p, Pointer: true,
		}
		if g.Press {
			glow.State |= effects.Press
		}
	}
	if glow != nil {
		entries = append(entries, *glow)
	}
	if s.fx.HasBg() && hasBg {
		s.SetBackdrop(true, 0.0)
	} else {
		s.SetBackdrop(false, 1.0)
	}
	s.SetTick(anim)
	if s.DrawEffects(entries) {
		moving = true
	}
	return moving
}
