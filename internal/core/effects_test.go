package core

import (
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/module/fx"
	"github.com/rs/zerolog"
)

type fxMod struct {
	fx *fx.MeterEffect
}

func (m *fxMod) Init(ctx *module.Ctx[module.None]) error {
	m.fx = fx.Meter(ctx)
	m.fx.SetLevel(0.5)
	return nil
}

func (m *fxMod) Render(w *module.Writer[module.None]) {
	w.Text(module.None{}, module.Use(m.fx))
}

func TestBlockEffectsAttachOverrideAndSuppress(t *testing.T) {
	if _, ok := module.Lookup("corefx"); !ok {
		module.Define(func() *fxMod { return &fxMod{} }, module.Def{Name: "corefx"})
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

	eng := New(bar, zerolog.New(io.Discard), Env{})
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

type dynMod struct {
	ch  chan int
	pct int
}

func (m *dynMod) Init(ctx *module.Ctx[module.None]) error {
	src := module.NewSource(func(emit func(int)) (module.Conn, error) {
		done := make(chan struct{})
		go func() {
			for {
				select {
				case v := <-m.ch:
					emit(v)
				case <-done:
					return
				}
			}
		}()
		return module.ConnFuncs{StopFn: func() { close(done) }}, nil
	})
	module.On(ctx, src, func(v int) { m.pct = v })
	return nil
}

func (m *dynMod) Render(w *module.Writer[module.P]) {
	w.Text(module.P{"pct": m.pct})
}

func TestDynamicEffectTemplateBinding(t *testing.T) {
	ch := make(chan int, 4)
	if _, ok := module.Lookup("coredynfx"); !ok {
		module.Define(func() *dynMod { return &dynMod{ch: ch, pct: 75} }, module.Def{Name: "coredynfx"})
	}
	res, err := effects.Install(effects.Options{
		Dir:     filepath.Join(t.TempDir(), "fx"),
		Cache:   filepath.Join(t.TempDir(), "cache"),
		Persist: false,
	}, effects.Builtins())
	if err != nil {
		t.Skipf("effects install unavailable: %v", err)
	}
	res.Set.Theme = func(name string) (float64, float64, float64, bool) {
		switch name {
		case "red":
			return 1, 0, 0, true
		case "green":
			return 0, 1, 0, true
		}
		return 0, 0, 0, false
	}

	src := `
left:
  - coredynfx:
      format: "{pct}%"
      effects:
        meter:
          strength: 0.5
          level: "{pct / 100}"
          tint: "{pct < 20 ? '@red' : '@green'}"
`
	f, issues := config.Load([]byte(src), "test.yaml")
	if len(issues) != 0 {
		t.Fatalf("load: %v", issues)
	}
	bar, ci := config.Compile(f)
	if len(ci) != 0 {
		t.Fatalf("compile: %v", ci)
	}

	eng := New(bar, zerolog.New(io.Discard), Env{})
	eng.SetEffects(res.Set)
	eng.Start()
	t.Cleanup(eng.Stop)

	readUpdate := func() []module.Segment {
		t.Helper()
		select {
		case u := <-eng.Updates():
			return u.Widest()
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for update")
			return nil
		}
	}

	first := readUpdate()
	if len(first) == 0 || len(first[0].Effects) != 1 || first[0].Effects[0].Params().Name() != "meter" {
		t.Fatalf("first update effects = %+v", first)
	}
	p1 := first[0].Effects[0].Params()

	// push low pct -> both level (State) and tint (@green -> @red) change
	ch <- 10
	second := readUpdate()
	if len(second) == 0 || len(second[0].Effects) != 1 {
		t.Fatalf("second update effects = %+v", second)
	}
	p2 := second[0].Effects[0].Params()
	if p1.Equal(p2) {
		t.Fatal("expected dynamic template update to change meter params and state")
	}
}

func TestApplyEffectsLiveRebind(t *testing.T) {
	if _, ok := module.Lookup("corefx"); !ok {
		module.Define(func() *fxMod { return &fxMod{} }, module.Def{Name: "corefx"})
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
        fade: true
`
	f, issues := config.Load([]byte(src), "test.yaml")
	if len(issues) != 0 {
		t.Fatalf("load: %v", issues)
	}
	bar, ci := config.Compile(f)
	if len(ci) != 0 {
		t.Fatalf("compile: %v", ci)
	}

	// start with nil effects (async startup mode)
	eng := New(bar, zerolog.New(io.Discard), Env{})
	eng.Start()
	t.Cleanup(eng.Stop)

	select {
	case u := <-eng.Updates():
		if len(u.Widest()) == 0 || len(u.Widest()[0].Effects) != 0 {
			t.Fatalf("before ApplyEffects, got effects %v", effectNames(u.Widest()[0].Effects))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial render")
	}

	// live-apply effects after startup; both module handle (meter) and config (fade) attach
	eng.ApplyEffects(res.Set)
	select {
	case u := <-eng.Updates():
		names := effectNames(u.Widest()[0].Effects)
		if len(names) != 2 || names[0] != "meter" || names[1] != "fade" {
			t.Fatalf("after ApplyEffects, got %v, want [meter fade]", names)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for post-ApplyEffects render")
	}
}
