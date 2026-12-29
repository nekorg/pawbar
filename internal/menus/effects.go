package menus

import (
	"context"
	"time"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

// effectColor looks up the colour names in effect parameters: the theme's
// variables, then the built-in ones. kitty answers for the palette, once
// per name and open.
func (s *Session) effectColor() func(string) (r, g, b float64, ok bool) {
	asked := map[string]vaxis.Color{}
	return func(name string) (r, g, b float64, ok bool) {
		if c, ok := s.Theme().Colors[name]; ok {
			return float64(c>>16&0xff) / 255, float64(c>>8&0xff) / 255, float64(c&0xff) / 255, true
		}
		c, seen := asked[name]
		if !seen {
			var err error
			if c, err = module.ParseColor("@" + name); err != nil {
				return 0, 0, 0, false
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if len(c.Params()) == 0 {
				c = s.vx.QueryForegroundContext(ctx)
			} else {
				c = s.vx.QueryColorContext(ctx, c)
			}
			asked[name] = c
		}
		rgb := c.Params()
		if len(rgb) != 3 {
			return 0, 0, 0, false
		}
		return float64(rgb[0]) / 255, float64(rgb[1]) / 255, float64(rgb[2]) / 255, true
	}
}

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
