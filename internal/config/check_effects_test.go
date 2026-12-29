package config

import (
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/effects"
)

func TestCheckEffects(t *testing.T) {
	known := EffectDecls(append(effects.Builtins(),
		effects.Effect{Name: "mine", Source: []byte("#define X\nstruct Params { float a; };")}))
	for name, d := range known {
		if d == nil && name != "mine" {
			t.Errorf("parameters of %s could not be read", name)
		}
	}
	for _, tc := range []struct{ src, want string }{
		{"left: [{clock: {effects: ripple}}]", ""},
		{"left: [{clock: {effects: none}}, {clock: {effects: false}}, {clock: {effects: ~}}]", ""},
		{"left: [{clock: {effects: {mine: {whatever: 1}}}}]", ""},
		{"left: [{ram: {effects: {meter: {level: \"{percent / 100}\", tint: \"@warning\"}}}}]", ""},
		{"left: [{clock: {maps: {effects: {a: b}}, format: \"{maps.effects.a}\"}}]", ""},
		{"theme: {vars: {accent: \"#ff0000\"}, menus: {effects: {ripple: {tint: \"@accent\"}}}}\nleft: [{clock: {effects: {pill: {fill: \"@accent\"}}}}]", ""},
		{"bar: {fullscreen_reveal: {effect: slide}}", ""},
		{"bar: {fullscreen_reveal: {effect: {drop: {spread: 0.2}}}}", ""},
		{"bar: {fullscreen_reveal: true}", ""},

		{"left: [{clock: {effects: riple}}]", `left[0].clock.effects: no effect "riple" (did you mean "ripple"?)`},
		{"left: [{clock: {effects: {pill: {radus: 3}}}}]", `left[0].clock.effects.pill: effect "pill" has no parameter "radus" (did you mean "radius"?)`},
		{"left: [{clock: {effects: {pill: {fill: \"@nosuch\"}}}}]", `left[0].clock.effects.pill.fill: unrecognised color "@nosuch"`},
		{"left: [{clock: {states: {hover: {effects: {glov: true}}}}}]", `left[0].clock.states.hover.effects: no effect "glov"`},
		{"left: [{ws: {item: {effects: {sprng: false}}}}]", `item.effects: no effect "sprng"`},
		{"left: [{group: {modules: [{clock: {effects: fde}}]}}]", `left[0].group.modules[0].clock.effects: no effect "fde"`},
		{"bar: {effects: shimer}", `bar.effects: no effect "shimer"`},
		{"theme: {defaults: {effects: {glo: false}}}", `theme.defaults.effects: no effect "glo"`},
		{"theme: {modules: {clock: {effects: rippl}}}", `theme.modules.clock.effects: no effect "rippl"`},
		{"theme: {menus: {effects: {glw: true}}}", `theme.menus.effects: no effect "glw"`},
		{"bar: {fullscreen_reveal: {effect: slid}}", `bar.fullscreen_reveal.effect: no effect "slid" (did you mean "slide"?)`},
		{"outputs: {eDP-1: {right: [{clock: {effects: pil}}]}}", `outputs.eDP-1.right[0].clock.effects: no effect "pil"`},
	} {
		f, issues := Load([]byte(tc.src), "")
		if len(issues) != 0 {
			t.Errorf("%s: %v", tc.src, issues)
		}
		got := f.CheckEffects(known)
		switch {
		case tc.want == "" && len(got) != 0:
			t.Errorf("%s: %v, want nothing", tc.src, got)
		case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0].Error(), tc.want) || got[0].Line == 0):
			t.Errorf("%s: %v, want %s", tc.src, got, tc.want)
		}
	}
}
