package core

import (
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/pkg/module"
	"github.com/rs/zerolog"
)

type fxMod struct {
	fx *module.Effect
}

func (m *fxMod) Init(ctx *module.Ctx) error {
	m.fx = ctx.Effect("meter")
	m.fx.SetState("level", 0.5)
	return nil
}

func (m *fxMod) Render(w *module.Writer) {
	w.Text(module.P{}, module.Use(m.fx))
}

func TestBlockEffectsAttachOverrideAndSuppress(t *testing.T) {
	if _, ok := module.Lookup("corefx"); !ok {
		module.Register(module.Def{
			Name: "corefx",
			New:  func() module.Module { return &fxMod{} },
		})
	}
	res, err := effects.Install(effects.Options{
		Dir:     filepath.Join(t.TempDir(), "fx"),
		Cache:   filepath.Join(t.TempDir(), "cache"),
		Persist: false,
	}, effects.Builtins())
	if err != nil {
		t.Skipf("effects install unavailable: %v", err)
	}

	src := `
left:
  - corefx:
      format: "a"
      effects:
        meter: { strength: 0.7 }
        fade: true
        glow: { amount: 0.4 }
  - corefx:
      format: "b"
      effects:
        meter: false
        glow: false
  - corefx:
      format: "c"
      effects: ~
`
	f, issues := config.Load([]byte(src), "test.yaml")
	if len(issues) != 0 {
		t.Fatalf("load: %v", issues)
	}
	bar, ci := config.Compile(f)
	if len(ci) != 0 {
		t.Fatalf("compile: %v", ci)
	}

	eng := New(bar, zerolog.New(io.Discard))
	eng.SetEffects(res.Set)
	eng.Start()
	t.Cleanup(eng.Stop)

	got := map[int][]module.Segment{}
	deadline := time.After(3 * time.Second)
	for len(got) < 3 {
		select {
		case u := <-eng.Updates():
			if len(u.Levels) > 0 && len(u.Levels[0]) > 0 {
				got[u.Index] = u.Levels[0]
			}
		case <-deadline:
			t.Fatalf("timed out waiting for 3 slots, got %d", len(got))
		}
	}

	// slot 0: overridden meter + config-attached fade, glow scaled to 0.4 (glow not attached as static segment effect)
	s0 := got[0][0]
	if len(s0.Effects) != 2 || s0.Effects[0].Params().Name() != "meter" || s0.Effects[1].Params().Name() != "fade" {
		t.Fatalf("slot 0 effects = %v", effectNames(s0.Effects))
	}
	if s0.HoverGlow == nil || s0.HoverGlow.Off || s0.HoverGlow.Params["amount"].Nums[0] != 0.4 {
		t.Fatalf("slot 0 hover glow = %+v", s0.HoverGlow)
	}

	// slot 1: meter suppressed, glow off
	s1 := got[1][0]
	if len(s1.Effects) != 0 {
		t.Fatalf("slot 1 effects = %v, want none", effectNames(s1.Effects))
	}
	if s1.HoverGlow == nil || !s1.HoverGlow.Off {
		t.Fatalf("slot 1 hover glow = %+v, want off", s1.HoverGlow)
	}

	// slot 2: effects: ~ clears module meter and turns glow off
	s2 := got[2][0]
	if len(s2.Effects) != 0 {
		t.Fatalf("slot 2 effects = %v, want none", effectNames(s2.Effects))
	}
	if s2.HoverGlow == nil || !s2.HoverGlow.Off {
		t.Fatalf("slot 2 hover glow = %+v, want off", s2.HoverGlow)
	}
}

func effectNames(list []module.Applied) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.Params().Name()
	}
	return out
}
