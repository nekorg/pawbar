package effects

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nekorg/katnip/shader"
)

const meterSrc = `#language slang 2026
import pawbar_v1;

[History(200)]
struct Params {
    float3 tint;
};

[Settle(500)]
struct State {
    [Target(120)] float shown;
    [Set] [Range(0, 10)] [Default(2)] float2 peak;
    float phase;
};

State update(State s, Ctx c, Params p) {
    s.phase = frac(s.phase + c.dt);
    return s;
}

float4 draw(float4 color, Ctx c, Params p, State s) {
    float4 h = c.history(c.px);
    return lerp(color, h, s.shown * 0.5) + float4(p.tint * s.phase * s.peak.x * 0.01, 0.0);
}
`

// a Target field without update, so it loads on any kitty
const level = `#language slang 2026
import pawbar_v1;

struct Params {
    float3 tint;
};

struct State {
    [Target(80)] float v;
};

float4 draw(float4 color, Ctx c, Params p, State s) {
    return float4(lerp(color.rgb, p.tint * color.a, s.v), color.a);
}
`

func TestInstallState(t *testing.T) {
	needTools(t)
	list := []Effect{{Name: "meter", File: "meter.slang", Source: []byte(meterSrc)}, {Name: "level", File: "level.slang", Source: []byte(level)}}
	o := Options{Dir: filepath.Join(t.TempDir(), "fx"), Cache: filepath.Join(t.TempDir(), "cache"), Persist: true}
	res, err := Install(o, list)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 {
		t.Fatalf("problems: %v", res.Problems)
	}
	d := res.Set.effects[res.Set.ids["meter"]-1].Decl
	want := []StateField{
		{Name: "shown", N: 1, Mode: Target, Half: 120, Lo: 0, Hi: 1},
		{Name: "peak", N: 2, Mode: SetOnce, Default: 2, Lo: 0, Hi: 10, Slot: 1},
		{Name: "phase", N: 1, Lo: 0, Hi: 1, Slot: 3},
	}
	if !d.Update || d.Settle != 500 || d.History != 200 || len(d.State) != 3 {
		t.Fatalf("decl %+v", d)
	}
	for i, f := range want {
		if d.State[i] != f {
			t.Errorf("field %d %+v, want %+v", i, d.State[i], f)
		}
	}
	if !res.Set.store || !res.Set.slots || res.Set.history != 200 {
		t.Fatalf("set store %v slots %v history %d", res.Set.store, res.Set.slots, res.Set.history)
	}
	pl, _ := os.ReadFile(filepath.Join(o.Dir, "katnip.pipeline"))
	for _, s := range []string{"textures a persist", "output_texture a", "output_texture persist", updater, dispatcher} {
		if !strings.Contains(string(pl), s) {
			t.Errorf("pipeline lacks %q:\n%s", s, pl)
		}
	}
	// the panel reads what the supervisor wrote
	set, err := Load(o.Dir)
	if err != nil || !set.slots || set.history != 200 {
		t.Fatalf("load: %v %+v", err, set)
	}

	// no persist: update cannot run, the effect is left out without a word
	o.Dir, o.Persist = filepath.Join(t.TempDir(), "fx"), false
	res, err = Install(o, list)
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("%v %v", err, res.Problems)
	}
	if res.Set.Has("meter") || !res.Set.Missing("meter") || !res.Set.Has("level") || res.Set.store {
		t.Fatal("without persist meter should be quietly out, level in, no store")
	}
	pl, _ = os.ReadFile(filepath.Join(o.Dir, "katnip.pipeline"))
	if strings.Contains(string(pl), "persist") {
		t.Fatalf("persist without persist:\n%s", pl)
	}
}

func TestStateDeclRejects(t *testing.T) {
	needTools(t)
	head := "#language slang 2026\nimport pawbar_v1;\nstruct Params { float a; };\n"
	draw := "float4 draw(float4 color, Ctx c, Params p, State s) { return color; }\n"
	upd := "State update(State s, Ctx c, Params p) { return s; }\n"
	cases := map[string]string{
		"update needs [Settle":  "struct State { float x; };\n" + upd + draw,
		"Settle is for effects": "[Settle(100)] struct State { float x; };\n" + draw,
		"only have one":         "struct State { [Set] [Target(10)] float x; };\n" + draw,
		"unknown field":         "struct State { [Set] float x; [Age(\"nope\")] float a; };\n" + draw,
		"must be Set or Target": "struct State { float x; [Age(\"x\")] float a; };\n" + draw,
		"scalar float":          "struct State { [Set] float x; [Age(\"x\")] float2 a; };\n" + draw,
		"do not apply to Age":   "struct State { [Set] float x; [Age(\"x\")] [Default(1)] float a; };\n" + draw,
		"float or float2":       "struct State { int x; };\n" + draw,
		"Range takes":           "struct State { [Range(1, 0)] float x; };\n" + draw,
		"outside Range":         "struct State { [Default(3)] float x; };\n" + draw,
		"half life":             "struct State { [Target(0)] float x; };\n" + draw,
		"goes on Params":        "[History(10)] struct State { float x; };\n" + draw,
	}
	var list []Effect
	names := map[string]string{}
	i := 0
	for want, src := range cases {
		name := "bad" + string(rune('a'+i))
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

func stateSet() *Set {
	d := Decl{
		Params: []Param{{Name: "a", Kind: Float, N: 1}},
		State: []StateField{
			{Name: "v", N: 1, Mode: Target, Half: 100, Lo: 0, Hi: 1},
			{Name: "p", N: 2, Mode: SetOnce, Lo: 0, Hi: 10, Default: 2, Slot: 1},
		},
	}
	s := newSet([]loaded{{Effect{Name: "m"}, d}}, nil)
	s.persist, s.store, s.slots = true, true, true
	return s
}

func f32at(b []byte, off int) float64 {
	return float64(math.Float32frombits(binary.BigEndian.Uint32(b[off:])))
}

func TestSlotsGiveOutAndMirror(t *testing.T) {
	set := stateSet()
	p, _ := set.New("m")
	var s slots
	s.reset(8)
	b := make([]byte, 3*stateBytes)
	now := time.Unix(100, 0)
	base, until := s.fill(p.Snapshot(), b, now, true)
	first := binary.BigEndian.Uint16(b[6:])
	if base != 0 || f32at(b, 8) != 2 || binary.BigEndian.Uint16(b[4:]) != first || until.After(now) {
		t.Fatalf("fresh: base %d block % x until %v", base, b, until)
	}
	// a second owner gets the next slots
	q, _ := set.New("m")
	if base, _ := s.fill(q.Snapshot(), make([]byte, 3*stateBytes), now, true); base != 3 {
		t.Fatalf("second owner at %d", base)
	}
	// a target set eases: the block carries the target and frames are
	// wanted until it lands
	_ = p.SetState("v", 1)
	base, until = s.fill(p.Snapshot(), b, now, true)
	if base != 0 || f32at(b, 0) != 1 || binary.BigEndian.Uint16(b[4:]) == first {
		t.Fatalf("set: block % x", b)
	}
	if want := now.Add(time.Duration(100 * math.Log2(65535) * float64(time.Millisecond))); until.Sub(want).Abs() > time.Millisecond {
		t.Fatalf("until %v, want %v", until.Sub(now), want.Sub(now))
	}
	// without slots the block carries the eased value itself
	var off slots
	off.reset(0)
	r, _ := set.New("m")
	off.fill(r.Snapshot(), b, now, false)
	_ = r.SetState("v", 1)
	off.fill(r.Snapshot(), b, now, false)
	if base, _ := off.fill(r.Snapshot(), b, now.Add(100*time.Millisecond), false); base != -1 || math.Abs(f32at(b, 0)-0.5) > 1e-6 {
		t.Fatalf("emulated: base %d value %v", base, f32at(b, 0))
	}
	// full: no slots, the eased value goes in the block
	if base, _ := s.fill(r.Snapshot(), b, now, true); base != -1 {
		t.Fatalf("over capacity at %d", base)
	}
}

//go:noinline
func fillOnce(s *slots, set *Set) {
	p, _ := set.New("m")
	s.fill(p.Snapshot(), make([]byte, 3*stateBytes), time.Now(), true)
}

func TestSlotsComeBackWhenOwnersGo(t *testing.T) {
	set := stateSet()
	var s slots
	s.reset(6)
	fillOnce(&s, set)
	fillOnce(&s, set)
	for range 10 {
		runtime.GC()
		if s.sweep(); len(s.owners) == 0 {
			break
		}
	}
	if len(s.owners) != 0 || s.take(6) != 0 {
		t.Fatalf("%d owners left after a sweep", len(s.owners))
	}
}

func TestEncodeState(t *testing.T) {
	set := stateSet()
	p, _ := set.New("m")
	st := make([]byte, 3*stateBytes)
	enc, _ := shader.NewEncoder(make([]byte, 400*3), fieldBytes)
	encode(enc, []Entry{{X1: 10, Params: p, state: st, slots: 7}, {X1: 10, Params: p, state: st, slots: -1}})
	d := enc.Data()
	if binary.BigEndian.Uint16(d[10:]) != 7 || binary.BigEndian.Uint16(d[entryBytes+10:]) != noSlots {
		t.Fatalf("slot fields % x", d[:2*entryBytes])
	}
	if o0, o1 := binary.BigEndian.Uint16(d[8:]), binary.BigEndian.Uint16(d[entryBytes+8:]); o1-o0 != uint16(4+len(st)) {
		t.Fatalf("blocks at %d and %d, want state after params", o0, o1)
	}
}

func TestStateAge(t *testing.T) {
	needTools(t)
	src := `#language slang 2026
import pawbar_v1;
struct Params { float a; };
struct State {
    [Target(80)] float level;
    [Age("level")] float age;
};
float4 draw(float4 color, Ctx c, Params p, State s) {
    return color + float4(s.level, s.age * 0.01, 0.0, 0.0);
}
`
	o := Options{Dir: filepath.Join(t.TempDir(), "fx"), Cache: filepath.Join(t.TempDir(), "cache"), Persist: true}
	res, err := Install(o, []Effect{{Name: "aged", File: "aged.slang", Source: []byte(src)}})
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("install: %v %v", err, res.Problems)
	}
	d := res.Set.effects[res.Set.ids["aged"]-1].Decl
	if d.Slots() != 1 || len(d.State) != 2 || d.State[1].Mode != Age || d.State[1].AgeOf != "level" || d.State[1].Slot != 0 {
		t.Fatalf("decl: slots=%d state=%+v", d.Slots(), d.State)
	}
	p, _ := res.Set.New("aged")
	if err := p.SetState("age", 1); err == nil {
		t.Error("SetState on Age field should fail")
	}
	// without persist, Go packs saturating age in ms into bytes 4..5
	var s slots
	s.reset(0)
	b := make([]byte, stateBytes)
	now := time.Unix(100, 0)
	s.fill(p.Snapshot(), b, now, false)
	if got := binary.BigEndian.Uint16(b[4:]); got != 0xffff {
		t.Fatalf("unwritten age = %d, want 65535", got)
	}
	_ = p.SetState("level", 1)
	s.fill(p.Snapshot(), b, now.Add(10*time.Millisecond), false)
	if got := binary.BigEndian.Uint16(b[4:]); got != 0 {
		t.Fatalf("just-written age = %d, want 0", got)
	}
	s.fill(p.Snapshot(), b, now.Add(260*time.Millisecond), false)
	if got := binary.BigEndian.Uint16(b[4:]); got != 250 {
		t.Fatalf("age after 250ms = %d, want 250", got)
	}
	s.fill(p.Snapshot(), b, now.Add(100*time.Second), false)
	if got := binary.BigEndian.Uint16(b[4:]); got != 0xffff {
		t.Fatalf("saturated age = %d, want 65535", got)
	}
}
