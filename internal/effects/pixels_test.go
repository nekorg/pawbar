package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rippleSrc = `#language slang 2026
import pawbar_v1;

[Pixels]
[Settle(300)]
[Margin(4)]
struct Params {
    [Default(1.0)] float gain;
};

float4 pixels(float4 prev, Ctx c, Params p) {
    float4 left = c.pixels(c.px - float2(1.0, 0.0));
    float4 seed = (c.state & HOVER) != 0u ? float4(0.0, 0.0, p.gain, 1.0) : float4(0.0);
    return max(seed, max(prev, left) * 0.9);
}

float4 draw(float4 color, Ctx c, Params p) {
    float4 st = c.pixels(c.px);
    return float4(saturate(color.rgb + st.rgb), max(color.a, st.a));
}
`

const pixelsWithStateSrc = `#language slang 2026
import pawbar_v1;

[Pixels]
[Animated]
struct Params {
    float unused;
};

struct State {
    [Target(100)] float intensity;
};

float4 pixels(float4 prev, Ctx c, Params p, State s) {
    return float4(s.intensity, prev.g * 0.9, 0.0, 1.0);
}

float4 draw(float4 color, Ctx c, Params p, State s) {
    return c.pixels(c.px);
}
`

// the bar as it was, which for a still bar is the bar
const trailSrc = `#language slang 2026
import pawbar_v1;

[History(50)]
struct Params {
    float unused;
};

float4 draw(float4 color, Ctx c, Params p) {
    return float4(c.history(c.px).rgb, 1.0);
}
`

func TestInstallPixels(t *testing.T) {
	needTools(t)
	list := []Effect{
		{Name: "ripple", File: "ripple.slang", Source: []byte(rippleSrc)},
		{Name: "pxstate", File: "pxstate.slang", Source: []byte(pixelsWithStateSrc)},
		{Name: "hist", File: "hist.slang", Source: []byte(trailSrc)},
	}
	o := Options{Dir: filepath.Join(t.TempDir(), "fx"), Cache: filepath.Join(t.TempDir(), "cache"), Persist: true}
	res, err := Install(o, list)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("install persist: %v %v", err, res.Problems)
	}
	if !res.Set.store || !res.Set.slots || res.Set.history != 50 {
		t.Fatalf("flags store=%v slots=%v history=%d", res.Set.store, res.Set.slots, res.Set.history)
	}
	r, ok := res.Set.New("ripple")
	if !ok || !r.Decl().Pixels || r.Decl().Settle != 300 || r.Decl().Margin != 4 {
		t.Fatalf("ripple decl: %+v ok=%v", r.Decl(), ok)
	}
	ps, ok := res.Set.New("pxstate")
	if !ok || !ps.Decl().Pixels || !ps.Decl().Animated || ps.Decl().Slots() != 1 {
		t.Fatalf("pxstate decl: %+v ok=%v", ps.Decl(), ok)
	}
	upd, err := os.ReadFile(filepath.Join(o.Dir, updater))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"STORE_IMAGE", "pawbar_pixels", "store_history", "min(d.time_since_last_render, 0.05)", "STORE_SLOT"} {
		if !strings.Contains(string(upd), want) {
			t.Errorf("updater lacks %q:\n%s", want, upd)
		}
	}
	// manifest round-trip preserves Pixels
	loaded, err := Load(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	lr, ok := loaded.New("ripple")
	if !ok || !lr.Decl().Pixels || lr.Decl().Settle != 300 {
		t.Fatalf("loaded ripple decl: %+v ok=%v", lr.Decl(), ok)
	}

	// without persist: Pixels effects are left out quietly
	o.Dir, o.Persist = filepath.Join(t.TempDir(), "fx-np"), false
	res, err = Install(o, list)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("no-persist: %v %v", err, res.Problems)
	}
	for _, name := range []string{"ripple", "pxstate"} {
		if res.Set.Has(name) || !res.Set.Missing(name) {
			t.Errorf("%s without persist: has=%v missing=%v", name, res.Set.Has(name), res.Set.Missing(name))
		}
	}
	if !res.Set.Has("hist") {
		t.Fatal("hist should still load without persist")
	}
}

func TestPixelsDeclRejects(t *testing.T) {
	needTools(t)
	head := "#language slang 2026\nimport pawbar_v1;\n"
	draw := "float4 draw(float4 color, Ctx c, Params p) { return color; }\n"
	pxfn := "float4 pixels(float4 prev, Ctx c, Params p) { return prev; }\n"
	cases := map[string]string{
		"Pixels needs a pixels":   "[Pixels] [Animated] struct Params { float a; };\n" + draw,
		"pixels needs [Pixels]":   "[Animated] struct Params { float a; };\n" + pxfn + draw,
		"History or Pixels":       "[Pixels] [History(50)] [Animated] struct Params { float a; };\n" + pxfn + draw,
		"Pixels needs [Animated]": "[Pixels] struct Params { float a; };\n" + pxfn + draw,
		"Pixels goes on Params":   "struct Params { float a; };\n[Pixels] struct State { float x; };\nfloat4 draw(float4 color, Ctx c, Params p, State s) { return color; }\n",
	}
	var list []Effect
	names := map[string]string{}
	i := 0
	for want, src := range cases {
		name := "badpx" + string(rune('a'+i))
		i++
		names[name] = want
		list = append(list, Effect{Name: name, File: name + ".slang", Source: []byte(head + src)})
	}
	res, _ := install(t, list)
	if len(res.Problems) != len(cases) {
		t.Fatalf("%d problems for %d bad effects: %v", len(res.Problems), len(cases), res.Problems)
	}
	for _, p := range res.Problems {
		if !strings.Contains(p.Err.Error(), names[p.Effect]) {
			t.Errorf("%s: %v, want %q", p.Effect, p.Err, names[p.Effect])
		}
	}
}
