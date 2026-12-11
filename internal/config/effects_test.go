package config

import (
	"maps"
	"path/filepath"
	"testing"

	"github.com/nekorg/pawbar/pkg/module"
)

func TestShaderSettings(t *testing.T) {
	bFalse := false
	bTrue := true
	for _, tc := range []struct {
		value string
		want  ShaderSettings
	}{
		{"false", ShaderSettings{}},
		{"true", ShaderSettings{Enabled: true}},
		{"{compile_all: true}", ShaderSettings{Enabled: true, CompileAll: true}},
		{"{enabled: false, compile_all: true}", ShaderSettings{CompileAll: true}},
		{"{enabled: true, compile_all: false}", ShaderSettings{Enabled: true}},
		{"{async: true}", ShaderSettings{Enabled: true, Async: true}},
		{"{async: true, prewarm_kitty: false, prewarm_unused: true}", ShaderSettings{Enabled: true, Async: true, PrewarmKitty: &bFalse, PrewarmUnused: true}},
		{"{prewarm_kitty: true}", ShaderSettings{Enabled: true, PrewarmKitty: &bTrue}},
	} {
		f, issues := Load([]byte("bar: {shaders: "+tc.value+"}"), "")
		if len(issues) != 0 || !f.Bar.Shaders.Equal(tc.want) {
			t.Errorf("shaders: %s = %+v, issues %v, want %+v", tc.value, f.Bar.Shaders, issues, tc.want)
		}
	}
	for _, value := range []string{"{compile_all: [true]}", "{compile_alll: true}", "{async: [true]}"} {
		if _, issues := Load([]byte("bar: {shaders: "+value+"}"), ""); len(issues) == 0 {
			t.Errorf("shaders: %s accepted, want config issue", value)
		}
	}
}

func TestRequiredEffectsUsesResolvedConfigAcrossOutputs(t *testing.T) {
	if _, ok := module.Lookup("fxrequirements"); !ok {
		module.Register(module.Def{
			Name:            "fxrequirements",
			New:             func() module.Module { return nil },
			AttachedEffects: []string{"meter", "spring"},
			HandlesMouse:    true,
		})
	}
	f, issues := Load([]byte(`
bar:
  effects: aurora
  menus:
    effects: dim
theme:
  defaults:
    effects: {glow: false, themed: true, overwritten: true}
    states:
      hover:
        effects: shimmer
left:
  - group:
      effects: prism
      tooltip: {format: group, effects: fog}
      modules:
        - fxrequirements:
            effects: {spring: false, overwritten: false}
            tooltip: {format: module, effects: tooltip}
            states:
              hover:
                effects: {ripple: true, disabled: false}
outputs:
  HDMI-A-1:
    bar:
      effects: screenbg
      menus:
        effects: screenmenu
      fullscreen_reveal: {effect: holo}
    right:
      - fxrequirements:
          effects: {spring: false, overwritten: false, screen: true}
`), "")
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	want := map[string]bool{
		"aurora": true, "dim": true, "themed": true, "shimmer": true,
		"prism": true, "fog": true, "tooltip": true, "ripple": true,
		"meter": true, "reveal.holo": true, "screen": true, "screenbg": true, "screenmenu": true,
	}
	if got := f.RequiredEffects(); !maps.Equal(got, want) {
		t.Errorf("required effects = %v, want %v", got, want)
	}
}

func TestEffectsYAMLAndCascade(t *testing.T) {
	if _, ok := module.Lookup("fxtest"); !ok {
		module.Register(module.Def{
			Name: "fxtest",
			New:  func() module.Module { return nil },
		})
	}
	src := `
bar:
  shaders: true
  effects_dir: myfx
theme:
  vars:
    accent: "#112233"
  defaults:
    effects:
      glow: { amount: 0.7 }
      meter: { strength: 0.2, tint: "@accent" }
left:
  - fxtest:
      format: "a"
      effects:
        meter: { strength: 0.4 }
      states:
        hover:
          effects:
            meter: { strength: 0.6 }
            ripple: true
  - fxtest:
      format: "b"
      effects: fade
  - fxtest:
      format: "c"
      effects: ~
  - fxtest:
      format: "d"
      effects:
        glow: false
`
	f, issues := Load([]byte(src), "/tmp/cfg/pawbar.yaml")
	if len(issues) != 0 {
		t.Fatalf("load issues: %v", issues)
	}
	if got := f.Bar.ResolveEffectsDir("/tmp/cfg/pawbar.yaml"); got != filepath.Join("/tmp/cfg", "myfx") {
		t.Fatalf("effects dir = %q", got)
	}
	bar, ci := Compile(f)
	if len(ci) != 0 {
		t.Fatalf("compile issues: %v", ci)
	}

	// slot 0: inherits glow + meter.tint, overrides meter.strength, hover adds ripple
	b0 := bar.Left[0].Table.ResolveBlock(nil)
	if b0.Effects == nil || b0.Effects.Items["glow"].Params["amount"].Nums[0] != 0.7 {
		t.Fatalf("slot 0 glow = %+v", b0.Effects)
	}
	if m := b0.Effects.Items["meter"]; m.Params["strength"].Nums[0] != 0.4 || m.Params["tint"].Color != "#112233" {
		t.Fatalf("slot 0 meter = %+v", m)
	}
	b0h := bar.Left[0].Table.ResolveBlock([]string{HoverState})
	if m := b0h.Effects.Items["meter"]; m.Params["strength"].Nums[0] != 0.6 || m.Params["tint"].Color != "#112233" {
		t.Fatalf("slot 0 hover meter = %+v", m)
	}
	if _, ok := b0h.Effects.Items["ripple"]; !ok {
		t.Fatalf("slot 0 hover missing ripple: %+v", b0h.Effects)
	}

	// slot 1: string shorthand `effects: fade` layers over theme.defaults
	b1 := bar.Left[1].Table.ResolveBlock(nil)
	if _, ok := b1.Effects.Items["fade"]; !ok {
		t.Fatalf("slot 1 missing fade: %+v", b1.Effects)
	}
	if _, ok := b1.Effects.Items["glow"]; !ok {
		t.Fatalf("slot 1 lost inherited glow: %+v", b1.Effects)
	}

	// slot 2: `effects: ~` sets Clear and turns hover glow off
	b2 := bar.Left[2].Table.ResolveBlock(nil)
	if b2.Effects == nil || !b2.Effects.Clear || len(b2.Effects.Items) != 0 {
		t.Fatalf("slot 2 clear = %+v", b2.Effects)
	}
	if g := b2.Effects.GlowSpec(); g == nil || !g.Off {
		t.Fatalf("slot 2 glow = %+v, want off", g)
	}

	// slot 3: `glow: false` turns off glow while keeping meter
	b3 := bar.Left[3].Table.ResolveBlock(nil)
	if g := b3.Effects.GlowSpec(); g == nil || !g.Off {
		t.Fatalf("slot 3 glow = %+v, want off", g)
	}
	if _, ok := b3.Effects.Items["meter"]; !ok {
		t.Fatalf("slot 3 lost meter: %+v", b3.Effects)
	}
}

func TestEffectsYAMLRejectsBadValues(t *testing.T) {
	if _, ok := module.Lookup("fxtest"); !ok {
		module.Register(module.Def{
			Name: "fxtest",
			New:  func() module.Module { return nil },
		})
	}
	for name, body := range map[string]string{
		"bad name":   "effects: BadName",
		"bad param":  "effects: { fade: { strength: notacolor } }",
		"long vec":   "effects: { fade: { v: [1, 2, 3, 4, 5] } }",
		"empty vec":  "effects: { fade: { v: [] } }",
		"bad spec":   "effects: { fade: 123 }",
	} {
		src := "left:\n  - fxtest:\n      format: a\n      " + body + "\n"
		f, _ := Load([]byte(src), "test.yaml")
		_, issues := Compile(f)
		if len(issues) == 0 {
			t.Errorf("%s: expected compile issue", name)
		}
	}
}

func TestKittyCmdEnvOverride(t *testing.T) {
	t.Setenv(KittyCmdEnv, "")
	f, issues := Load([]byte("bar:\n  kitty:\n    command: /from/yaml\n"), "test.yaml")
	if issues.Fatal() {
		t.Fatalf("unexpected issues: %v", issues)
	}
	if f.Bar.Kitty.Command != "/from/yaml" {
		t.Fatalf("yaml command = %q, want /from/yaml", f.Bar.Kitty.Command)
	}

	t.Setenv(KittyCmdEnv, "/from/env/kitty")
	f, issues = Load([]byte("bar:\n  kitty:\n    command: /from/yaml\n"), "test.yaml")
	if issues.Fatal() {
		t.Fatalf("unexpected issues: %v", issues)
	}
	if f.Bar.Kitty.Command != "/from/env/kitty" {
		t.Fatalf("env override command = %q, want /from/env/kitty", f.Bar.Kitty.Command)
	}
}
