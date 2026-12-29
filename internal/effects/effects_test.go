package effects

import (
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nekorg/katnip/shader"
)

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"glow": true, "pulse_fast": true, "mpris.wave": true, "a1": true,
		"": false, "Glow": false, "1a": false, "a.b.c": false, "a__b": false, "a-b": false, ".a": false, "a.": false,
	} {
		if ValidName(name) != want {
			t.Errorf("ValidName(%q) = %v", name, !want)
		}
	}
	if module("mpris.wave") != "fx_mpris__wave" || module("mpris_wave") == module("mpris.wave") {
		t.Fatal("dotted names clash with underscored ones")
	}
}

func TestSplitKeepsLineNumbers(t *testing.T) {
	src := "#language slang 2026\nimport pawbar_v1;\nimport noise; // mine\n\nfloat x;\n"
	imports, body := split([]byte(src))
	if len(imports) != 1 || imports[0] != "noise" {
		t.Fatalf("imports = %v, want only the effect's own", imports)
	}
	if strings.Count(body, "\n") != strings.Count(src, "\n") || !strings.HasSuffix(body, "\n\n\n\nfloat x;\n") {
		t.Fatalf("body moved lines:\n%q", body)
	}
}

func testSet() *Set {
	return newSet([]loaded{
		{Effect{Name: "glow"}, Decl{Params: []Param{{Name: "amount", Kind: Float, N: 1, Default: 1, Lo: 0, Hi: 1}}}},
		{Effect{Name: "mix"}, Decl{Params: []Param{
			{Name: "n", Kind: Int, N: 1, Default: -3},
			{Name: "on", Kind: Bool, N: 1, Default: 1, Offset: 4},
			{Name: "tint", Kind: Float, N: 4, Color: "#ff0000", Offset: 8},
			{Name: "count", Kind: Uint, N: 2, Default: 7, Offset: 24},
		}}},
	}, []string{"ember"})
}

func u32(b []byte, off int) uint32  { return binary.BigEndian.Uint32(b[off:]) }
func f32(b []byte, off int) float32 { return math.Float32frombits(u32(b, off)) }

func TestParamsDefaultsAndSet(t *testing.T) {
	s := testSet()
	p, ok := s.New("mix")
	if !ok {
		t.Fatal("no mix")
	}
	if int32(u32(p.b, 0)) != -3 || u32(p.b, 4) != 1 || f32(p.b, 8) != 1 || f32(p.b, 12) != 0 || f32(p.b, 20) != 1 || u32(p.b, 28) != 7 {
		t.Fatalf("defaults % x", p.b)
	}
	if err := p.Set("count", 2, -5); err != nil || u32(p.b, 24) != 2 || u32(p.b, 28) != 0 {
		t.Fatalf("uint set: %v % x", err, p.b[24:])
	}
	if p.Set("count", 1) == nil || p.Set("nope", 1) == nil {
		t.Fatal("wrong arity or name went through")
	}
	if err := p.SetColor("tint", 1, 1, 1, 0.5); err != nil || f32(p.b, 16) != 1 || f32(p.b, 20) != 0.5 {
		t.Fatalf("colour: %v", err)
	}
	g, _ := s.New("glow")
	_ = g.Set("amount", 3)
	if f32(g.b, 0) != 1 {
		t.Fatal("Range did not clamp")
	}
	if _, ok := s.New("ember"); ok {
		t.Fatal("made params for an effect the set does not have")
	}
}

func TestEncodeTable(t *testing.T) {
	s := testSet()
	px := make([]byte, 100*3)
	enc, err := shader.NewEncoder(px, fieldBytes)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := s.New("glow")
	_ = g.Set("amount", 0.5)
	m, _ := s.New("mix")
	n := encode(enc, []Entry{
		{X0: 10, X1: 50, Y0: 4, Y1: 24, PadL: 6, PadR: 8, State: Hover, Since: 1500 * time.Millisecond, Params: g},
		{X0: 1, X1: 2},
		{X0: 60, X1: 90, Triggered: time.Now().Add(-2 * time.Second), Params: m},
	})
	if n != 2 {
		t.Fatalf("encoded %d, want the two with effects", n)
	}
	f, d := enc.Fields(), enc.Data()
	if f[0] != format || f[1] != 2 {
		t.Fatalf("fields % x", f[:2])
	}
	want := []byte{0, 10, 0, 50, 1, Hover, 0x05, 0xdc, 0, 50, 0xff, 0xff, 0, 4, 0, 24, 6, 8, 255, 0, noClip, 0, 0, 0xff, 0xff}
	if string(d[:entryBytes]) != string(want) {
		t.Fatalf("entry 0 % x, want % x", d[:entryBytes], want)
	}
	if d[entryBytes+4] != 2 || binary.BigEndian.Uint16(d[entryBytes+8:]) != 54 || f32(d, 50) != 0.5 {
		t.Fatalf("entry 1 or glow's block: % x", d[entryBytes:54])
	}
	if ms := binary.BigEndian.Uint16(d[entryBytes+23:]); ms < 2000 || ms > 2500 {
		t.Fatalf("entry 1 triggered %d ms ago, want about 2000", ms)
	}
	// out of room: the table and every block have to fit, the last goes
	small := make([]byte, 20*3)
	enc, _ = shader.NewEncoder(small, fieldBytes)
	if n := encode(enc, []Entry{{Params: g}, {Params: m}}); n != 1 {
		t.Fatalf("encoded %d into a short strip, want 1", n)
	}
}

func needTools(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"kitty", shader.Slangc()[0]} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("no %s", bin)
		}
	}
}

func install(t *testing.T, list []Effect) (Result, Options) {
	t.Helper()
	needTools(t)
	o := Options{Dir: filepath.Join(t.TempDir(), "fx"), Cache: filepath.Join(t.TempDir(), "cache")}
	res, err := Install(o, list)
	if err != nil {
		t.Fatal(err)
	}
	return res, o
}

const ember = `#language slang 2026
import pawbar_v1;

[Margin(6)]
struct Params {
    [Range(0.5, 2)] float speed;
    [Color("@accent")] float3 tint;
    int2 steps;
    bool on;
};

float4 draw(float4 color, Ctx c, Params p) {
    float k = p.on ? sin(c.time * p.speed) * float(p.steps.x) : 0.0;
    return float4(lerp(color.rgb, p.tint * color.a, saturate(k)), color.a);
}
`

func TestInstallBuiltinsAndAUserEffect(t *testing.T) {
	res, o := install(t, append(Builtins(), Effect{Name: "ember", File: "ember.slang", Source: []byte(ember)}))
	if len(res.Problems) != 0 {
		t.Fatalf("problems: %v", res.Problems)
	}
	if res.Override != "custom_shaders="+filepath.Join(o.Dir, "katnip.pipeline") {
		t.Fatalf("override %q", res.Override)
	}
	d := res.Set.effects[res.Set.ids["ember"]-1].Decl
	want := []Param{
		{Name: "speed", Kind: Float, N: 1, Default: 0.5, Lo: 0.5, Hi: 2},
		{Name: "tint", Kind: Float, N: 3, Color: "@accent", Offset: 4},
		{Name: "steps", Kind: Int, N: 2, Offset: 16},
		{Name: "on", Kind: Bool, N: 1, Offset: 24},
	}
	if d.Margin != 6 || len(d.Params) != len(want) {
		t.Fatalf("decl %+v", d)
	}
	for i := range want {
		if d.Params[i] != want[i] {
			t.Errorf("param %d = %+v, want %+v", i, d.Params[i], want[i])
		}
	}
	g, ok := res.Set.New("glow")
	if !ok || f32(g.b, 0) != 1 {
		t.Fatal("glow is not in the set with amount 1")
	}
	// what kitty gets compiles as kitty compiles it
	c, err := shader.NewChecker(filepath.Join(t.TempDir(), "k"), "", map[string][]byte{library: librarySource})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range res.Set.effects {
		m := module(l.Name) + ".slang"
		src, err := os.ReadFile(filepath.Join(o.Dir, m))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Module(m, src); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	src, err := os.ReadFile(filepath.Join(o.Dir, "pawbar_fx.slang"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Module("pawbar_fx.slang", src); err != nil {
		t.Fatalf("pawbar_fx.slang: %v", err)
	}
	loaded, err := Load(o.Dir)
	if err != nil || loaded.ids["ember"] != res.Set.ids["ember"] || !loaded.Has("glow") {
		t.Fatalf("manifest: %v %v", err, loaded)
	}
}

func TestBuiltinsInstallWithAndWithoutPersist(t *testing.T) {
	needTools(t)

	// without persist: glow, meter, fade load; spring is left out quietly
	noPersist := Options{Dir: t.TempDir(), Cache: t.TempDir(), Persist: false}
	res, err := Install(noPersist, Builtins())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 {
		t.Fatalf("without persist problems: %v", res.Problems)
	}
	for _, name := range []string{"glow", "meter", "fade", "reveal.drop", "reveal.slide"} {
		if !res.Set.Has(name) {
			t.Errorf("without persist: missing %s", name)
		}
	}
	if res.Set.Has("spring") || !res.Set.Missing("spring") {
		t.Errorf("without persist: want spring quietly left out, got has=%v missing=%v", res.Set.Has("spring"), res.Set.Missing("spring"))
	}

	// with persist: all four builtins load with store, slots and history enabled
	withPersist := Options{Dir: t.TempDir(), Cache: noPersist.Cache, Persist: true}
	res, err = Install(withPersist, Builtins())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 {
		t.Fatalf("with persist problems: %v", res.Problems)
	}
	for _, name := range []string{"glow", "meter", "fade", "spring", "reveal.drop", "reveal.slide"} {
		if !res.Set.Has(name) {
			t.Errorf("with persist: missing %s", name)
		}
	}
	if !res.Set.store || !res.Set.slots || res.Set.history != 60 {
		t.Errorf("pipeline flags: store=%v slots=%v history=%d", res.Set.store, res.Set.slots, res.Set.history)
	}
	meter, _ := res.Set.New("meter")
	if f, ok := meter.Decl().Field("level"); !ok || f.Mode != Target || f.Half != 60 {
		t.Errorf("meter level field = %+v (ok=%v)", f, ok)
	}
	fade, _ := res.Set.New("fade")
	if fade.Decl().History != 60 {
		t.Errorf("fade history = %d, want 60", fade.Decl().History)
	}
	spring, _ := res.Set.New("spring")
	sd := spring.Decl()
	if !sd.Update || sd.Settle != 450 || sd.Margin != 6 || sd.Slots() != 3 {
		t.Errorf("spring decl = %+v", sd)
	}
}

func TestInstallLeavesOutBrokenEffects(t *testing.T) {
	broken := strings.Replace(ember, "float k =", "float k = missing +", 1)
	res, o := install(t, append(Builtins(),
		Effect{Name: "ember", File: "ember.slang", Source: []byte(broken)},
		Effect{Name: "glow", File: "mine/glow.slang", Source: []byte(ember)},
		Effect{Name: "Bad", File: "bad.slang", Source: []byte(ember)},
		Effect{Name: "wrongtype", File: "wt.slang", Source: []byte(strings.Replace(ember, "bool on;", "bool on;\n    float2x2 m;", 1))},
		Effect{Name: "bits", File: "bits.slang", Source: []byte(strings.Replace(ember, "float(p.steps.x)", "asfloat(p.steps.x)", 1))},
	))
	got := map[string]string{}
	for _, p := range res.Problems {
		got[p.Effect] = p.Err.Error()
	}
	// the error points into the user's file, at the line they wrote
	if !strings.Contains(got["ember"], "ember.slang:13:") || !strings.Contains(got["ember"], "missing") {
		t.Errorf("ember: %q", got["ember"])
	}
	if !strings.Contains(got["glow"], "another effect") || !strings.Contains(got["Bad"], "name") || !strings.Contains(got["wrongtype"], "not a parameter type") ||
		!strings.Contains(got["bits"], "profile") {
		t.Errorf("problems: %v", got)
	}
	if !res.Set.Has("glow") || res.Set.Has("ember") {
		t.Fatal("wrong effects loaded")
	}
	if b, _ := os.ReadFile(filepath.Join(o.Dir, "pawbar_fx.slang")); strings.Contains(string(b), "fx_ember") {
		t.Fatal("the dispatcher still calls the broken effect")
	}
	// a second run answers from the cache, failures too
	if err := os.RemoveAll(filepath.Join(o.Cache, "lib")); err != nil {
		t.Fatal(err)
	}
	again, err := Install(o, []Effect{{Name: "ember", File: "ember.slang", Source: []byte(broken)}})
	if err != nil || len(again.Problems) != 1 || again.Problems[0].Err.Error() != got["ember"] {
		t.Fatalf("cached run: %v %v", err, again.Problems)
	}
}

const meter = `#language slang 2026
import pawbar_v1;

[Trigger(600)]
struct Params {
    [Max(32)] Bulk levels;
    [Color("#00ff00")] float3 tint;
    Bulk spare;
};

float4 draw(float4 color, Ctx c, Params p) {
    uint i = uint((c.px.x - c.rect.x) / max(c.rect.z - c.rect.x, 1.0) * float(p.levels.len));
    float k = c.unorm_at(p.levels, i) * float(c.byte_at(p.spare, 0u) == 0u);
    return float4(lerp(color.rgb, p.tint * color.a, k), color.a);
}
`

const spinner = `#language slang 2026
import pawbar_v1;

[Animated]
struct Params { float speed; };

float4 draw(float4 color, Ctx c, Params p) {
    return color * (0.5 + 0.5 * sin(c.time * p.speed));
}
`

func TestNeedsFrames(t *testing.T) {
	decl := func(src string) *Decl {
		d, err, ok := parseDeclFast([]byte(src))
		if err != nil || !ok {
			t.Fatalf("parse: %v, ok %v", err, ok)
		}
		d.UsesClock = usesClock([]byte(src))
		return &d
	}
	with := func(read string) string { return strings.Replace(spinner, "c.time", read, 1) }
	kitty, old := &Set{ticks: true}, &Set{}
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"kitty's clock", spinner, false},
		{"since", with("c.since"), true},
		{"triggered", with("c.triggered"), true},
		{"raw strip", with("pv1_u16(c, 6u)"), true},
		{"an import", strings.Replace(spinner, "import pawbar_v1;", "import pawbar_v1;\nimport mine;", 1), true},
		{"not animated", strings.Replace(with("c.since"), "[Animated]", "", 1), false},
	} {
		d := decl(tc.src)
		if got := kitty.NeedsFrames(d); got != tc.want {
			t.Errorf("%s: NeedsFrames = %v, want %v", tc.name, got, tc.want)
		}
		if got := old.NeedsFrames(d); got != d.Animated {
			t.Errorf("%s, no tick group: NeedsFrames = %v, want %v", tc.name, got, d.Animated)
		}
	}
}

func TestPaused(t *testing.T) {
	changed := PauseChanged()
	SetPaused(true)
	t.Cleanup(func() { SetPaused(false) })
	select {
	case <-changed:
	default:
		t.Fatal("nobody was told")
	}
	if set := (&Set{}); set.NeedsFrames(&Decl{Animated: true}) {
		t.Error("a paused effect still asks for frames")
	}
	entry := func(d Decl) Entry {
		return Entry{X1: 10, State: Hover, Since: time.Second, Triggered: time.Now(), Params: Params{id: 1, decl: &d}}
	}
	for _, tc := range []struct {
		name             string
		d                Decl
		state            uint8
		since, triggered bool // still counting
	}{
		{"animated", Decl{Animated: true}, Hover | statePaused, false, false},
		{"animated, lingers", Decl{Animated: true, Linger: 100}, Hover | statePaused, false, true},
		{"trigger", Decl{Trigger: 100}, Hover, true, true},
	} {
		enc, err := shader.NewEncoder(make([]byte, 100*3), fieldBytes)
		if err != nil {
			t.Fatal(err)
		}
		if n := encode(enc, []Entry{entry(tc.d)}); n != 1 {
			t.Fatalf("%s: %d entries fit", tc.name, n)
		}
		b := enc.Data()
		if b[5] != tc.state {
			t.Errorf("%s: state %#x, want %#x", tc.name, b[5], tc.state)
		}
		since, trig := binary.BigEndian.Uint16(b[6:]) != 0xffff, binary.BigEndian.Uint16(b[23:]) != 0xffff
		if since != tc.since || trig != tc.triggered {
			t.Errorf("%s: since counts %v, triggered %v, want %v, %v", tc.name, since, trig, tc.since, tc.triggered)
		}
	}
}

func TestInstallBulkAndTiming(t *testing.T) {
	both := strings.Replace(spinner, "[Animated]", "[Animated] [Trigger(10)]", 1)
	maxOnFloat := strings.Replace(spinner, "float speed;", "[Max(4)] float speed;", 1)
	lingerTrigger := strings.Replace(spinner, "[Animated]", "[Trigger(10)] [Linger(10)]", 1)
	lingerAnim := strings.Replace(spinner, "[Animated]", "[Animated] [Linger(250)]", 1)
	res, _ := install(t, []Effect{
		{Name: "meter", File: "meter.slang", Source: []byte(meter)},
		{Name: "spinner", File: "spinner.slang", Source: []byte(spinner)},
		{Name: "both", File: "both.slang", Source: []byte(both)},
		{Name: "maxfloat", File: "mf.slang", Source: []byte(maxOnFloat)},
		{Name: "lingertrig", File: "lt.slang", Source: []byte(lingerTrigger)},
		{Name: "lingeranim", File: "la.slang", Source: []byte(lingerAnim)},
	})
	got := map[string]string{}
	for _, p := range res.Problems {
		got[p.Effect] = p.Err.Error()
	}
	if len(got) != 3 || !strings.Contains(got["both"], "not both") || !strings.Contains(got["maxfloat"], "Max is for Bulk") ||
		!strings.Contains(got["lingertrig"], "Trigger or Linger") {
		t.Fatalf("problems: %v", got)
	}
	if !res.Set.Missing("both") || res.Set.Missing("nope") {
		t.Fatal("left out effects are not missing, or made up ones are")
	}
	m := res.Set.effects[res.Set.ids["meter"]-1].Decl
	want := []Param{
		{Name: "levels", Kind: Bulk, N: 1, Max: 32},
		{Name: "tint", Kind: Float, N: 3, Color: "#00ff00", Offset: 4},
		{Name: "spare", Kind: Bulk, N: 1, Max: defaultBulk, Offset: 16},
	}
	if m.Trigger != 600 || m.Animated || len(m.Params) != len(want) {
		t.Fatalf("meter %+v", m)
	}
	for i := range want {
		if m.Params[i] != want[i] {
			t.Errorf("param %d = %+v, want %+v", i, m.Params[i], want[i])
		}
	}
	if s := res.Set.effects[res.Set.ids["spinner"]-1].Decl; !s.Animated || s.Trigger != 0 || s.UsesClock {
		t.Fatalf("spinner %+v", s)
	}
	if s := res.Set.effects[res.Set.ids["lingeranim"]-1].Decl; !s.Animated || s.Linger != 250 {
		t.Fatalf("lingeranim %+v", s)
	}
}

func bulkSet() *Set {
	return newSet([]loaded{
		{Effect{Name: "meter"}, Decl{Trigger: 600, Params: []Param{
			{Name: "levels", Kind: Bulk, N: 1, Max: 4},
			{Name: "tint", Kind: Float, N: 3, Color: "@accent", Offset: 4},
		}}},
		{Effect{Name: "glow"}, Decl{Params: []Param{{Name: "amount", Kind: Float, N: 1, Default: 1}}}},
	}, nil)
}

func TestBulkSnapshotAndTheme(t *testing.T) {
	s := bulkSet()
	accent := 1.0
	s.Theme = func(name string) (float64, float64, float64, bool) {
		if name != "accent" {
			return 0, 0, 0, false
		}
		return accent, 0, 0, true
	}
	p, _ := s.New("meter")
	if f32(p.b, 4) != 1 || f32(p.b, 8) != 0 {
		t.Fatalf("tint did not come from the theme: % x", p.b)
	}
	if p.Set("levels", 1) == nil || p.SetBulk("tint", nil) == nil || p.SetBulk("nope", nil) == nil {
		t.Fatal("Bulk and number setters mixed up")
	}
	if err := p.SetBulk("levels", []byte{1, 2, 3, 4, 5, 6}); err != nil || string(p.bulk[0]) != "\x01\x02\x03\x04" {
		t.Fatalf("Max did not cut: %v %v", err, p.bulk[0])
	}
	snap := p.Snapshot()
	_ = p.SetBulk("levels", []byte{9})
	if string(snap.bulk[0]) != "\x01\x02\x03\x04" || snap.Equal(p) {
		t.Fatal("a snapshot shares bulk with what it was taken from")
	}
	// a reload changes the theme, the next snapshot follows it
	accent = 0.5
	if f32(p.Snapshot().b, 4) != float32(linear(0.5)) || f32(snap.b, 4) != 1 {
		t.Fatal("snapshots do not follow the theme, or old ones changed")
	}
	// a colour set from code stops following
	_ = p.SetColor("tint", 0, 0, 1, 1)
	accent = 1
	if f32(p.Snapshot().b, 4) != 0 {
		t.Fatal("a set colour went back to the theme")
	}
	q := p.Snapshot()
	if !q.Equal(p.Snapshot()) {
		t.Fatal("two snapshots of the same values differ")
	}
	_ = q.SetBulk("levels", []byte{9, 9})
	if q.Equal(p) {
		t.Fatal("different bulk compares equal")
	}
}

// kitty answers for palette colours after the first frames are built
func TestColorDefaultAlpha(t *testing.T) {
	for color, want := range map[string]float32{"#ff0000": 1, "#ff000080": 128.0 / 255} {
		s := newSet([]loaded{{Effect{Name: "x"}, Decl{Params: []Param{{Name: "tint", Kind: Float, N: 4, Color: color}}}}}, nil)
		p, _ := s.New("x")
		if f32(p.b, 0) != 1 || f32(p.b, 12) != want {
			t.Errorf("%s: red %v alpha %v", color, f32(p.b, 0), f32(p.b, 12))
		}
	}
}

func TestLateThemeColor(t *testing.T) {
	s := bulkSet()
	known := false
	s.Theme = func(string) (float64, float64, float64, bool) { return 1, 0, 0, known }
	p, _ := s.New("meter")
	if f32(p.b, 4) != 0 {
		t.Fatal("an unknown colour was drawn")
	}
	known = true
	if c := p.current(); f32(c.b, 4) != 1 || f32(p.b, 4) != 0 {
		t.Fatal("the answer was not picked up, or the original changed")
	}
	if g, _ := s.New("glow"); &g.current().b[0] != &g.b[0] {
		t.Fatal("copied an effect without theme colours")
	}
}

func TestEncodeBulk(t *testing.T) {
	s := bulkSet()
	m, _ := s.New("meter")
	_ = m.SetBulk("levels", []byte{10, 20, 30})
	_ = m.SetColor("tint", 1, 1, 1, 1)
	g, _ := s.New("glow")
	enc, _ := shader.NewEncoder(make([]byte, 100*3), fieldBytes)
	if n := encode(enc, []Entry{{X0: 1, X1: 9, Params: m}, {Params: g}}); n != 2 {
		t.Fatalf("encoded %d", n)
	}
	d := enc.Data()
	// table 50, meter's block 16, glow's 4, then the bulk
	if binary.BigEndian.Uint16(d[8:]) != 50 || binary.BigEndian.Uint16(d[entryBytes+8:]) != 66 {
		t.Fatalf("block offsets % x", d[:50])
	}
	at, n := binary.BigEndian.Uint16(d[50:]), binary.BigEndian.Uint16(d[52:])
	if at != 70 || n != 3 || string(d[at:at+n]) != "\x0a\x14\x1e" {
		t.Fatalf("bulk at %d len %d: % x", at, n, d[50:76])
	}
	if f32(d, 54) != 1 || f32(d, 66) != 1 {
		t.Fatal("blocks around the descriptor moved")
	}
	// m's own block keeps a zero descriptor, encode patches the strip only
	if u32(m.b, 0) != 0 {
		t.Fatal("encode wrote into the params")
	}
}

func TestEncodeDropOrder(t *testing.T) {
	s := bulkSet()
	m, _ := s.New("meter")
	_ = m.SetBulk("levels", []byte{1, 2, 3, 4})
	g, _ := s.New("glow")
	at := func(d []byte, i int) uint16 { return binary.BigEndian.Uint16(d[i*entryBytes:]) }
	for _, tc := range []struct {
		name string
		// data bytes, whole pixels
		bytes int
		x0s   []uint16
	}{
		// meter 25+16+4, glow 25+4 twice: 103 with bulk, 99 without
		{"fits", 105, []uint16{1, 2, 3}},
		{"bulk goes first", 99, []uint16{1, 2, 3}},
		{"then the last non pointer entry", 90, []uint16{1, 2}},
		{"pointer entries last", 45, []uint16{2}},
		{"nothing fits", 24, []uint16{}},
	} {
		enc, err := shader.NewEncoder(make([]byte, (shader.HeaderPixels+(fieldBytes+2)/3)*3+tc.bytes), fieldBytes)
		if err != nil || len(enc.Data()) != tc.bytes {
			t.Fatalf("%s: %v", tc.name, err)
		}
		n := encode(enc, []Entry{
			{X0: 1, Params: m},
			{X0: 2, Params: g, Pointer: true},
			{X0: 3, Params: g},
		})
		got := make([]uint16, n)
		for i := range got {
			got[i] = at(enc.Data(), i)
		}
		if !slices.Equal(got, tc.x0s) {
			t.Errorf("%s: kept %v, want %v", tc.name, got, tc.x0s)
		}
		// meter's levels descriptor, first in its block
		if n > 0 && got[0] == 1 {
			sent := binary.BigEndian.Uint16(enc.Data()[n*entryBytes+2:]) == 4
			if sent != (tc.bytes >= 103) {
				t.Errorf("%s: bulk sent %v", tc.name, sent)
			}
		}
	}
}

func TestManifestKeepsPersist(t *testing.T) {
	for _, on := range []bool{false, true} {
		dir := t.TempDir()
		s := newSet(nil, nil)
		s.persist = on
		if err := s.save(filepath.Join(dir, manifestFile)); err != nil {
			t.Fatal(err)
		}
		got, err := Load(dir)
		if err != nil || got.Persist() != on {
			t.Fatalf("persist %v: loaded %v, %v", on, got.Persist(), err)
		}
	}
	if (*Set)(nil).Persist() {
		t.Fatal("a nil set uses persist")
	}
}

func TestEncodeActiveHoverRectsAndFallbackClip(t *testing.T) {
	s := newSet([]loaded{
		{Effect{Name: "pill"}, Decl{Stage: StageBg, HasMask: true, Params: []Param{{Name: "r", Kind: Float, N: 1}}}},
		{Effect{Name: "indicator"}, Decl{Stage: StageBg, UsesRects: true, Params: []Param{{Name: "r", Kind: Float, N: 1}}}},
		{Effect{Name: "shimmer"}, Decl{Stage: StageFx, Params: []Param{{Name: "k", Kind: Float, N: 1}}}},
	}, nil)
	pill, _ := s.New("pill")
	ind, _ := s.New("indicator")
	shim, _ := s.New("shimmer")
	enc, err := shader.NewEncoder(make([]byte, 160*3), fieldBytes)
	if err != nil {
		t.Fatal(err)
	}
	n := encode(enc, []Entry{
		{X0: 0, X1: 200, ClipID: 10, Params: pill},
		{X0: 0, X1: 200, ClipID: 10, HasActive: true, ActiveRect: [4]int{12, 2, 48, 30}, HasHover: true, HoverRect: [4]int{52, 2, 88, 30}, Params: ind},
		// child shimmer has its own ClipID 20 (no child mask), falls back to group ClipID 10
		{X0: 12, X1: 48, ClipID: 20, FallbackClipID: 10, HasActive: true, ActiveRect: [4]int{1, 2, 3, 4}, Params: shim},
	})
	if n != 3 {
		t.Fatalf("encoded %d, want 3", n)
	}
	d := enc.Data()
	// entry 0: pill (no aux)
	if aux0 := binary.BigEndian.Uint16(d[21:23]); aux0 != 0 {
		t.Fatalf("pill aux = %d, want 0", aux0)
	}
	// entry 1: indicator (has active + hover rects in aux)
	aux1 := int(binary.BigEndian.Uint16(d[entryBytes+21 : entryBytes+23]))
	if aux1 == 0 {
		t.Fatal("indicator aux = 0, want non-zero")
	}
	if d[aux1] != auxActive|auxHover {
		t.Fatalf("indicator aux flags = %d, want %d", d[aux1], auxActive|auxHover)
	}
	gotAct := [4]uint16{
		binary.BigEndian.Uint16(d[aux1+1:]),
		binary.BigEndian.Uint16(d[aux1+3:]),
		binary.BigEndian.Uint16(d[aux1+5:]),
		binary.BigEndian.Uint16(d[aux1+7:]),
	}
	if gotAct != [4]uint16{12, 2, 48, 30} {
		t.Fatalf("active_rect = %v, want [12 2 48 30]", gotAct)
	}
	gotHov := [4]uint16{
		binary.BigEndian.Uint16(d[aux1+9:]),
		binary.BigEndian.Uint16(d[aux1+11:]),
		binary.BigEndian.Uint16(d[aux1+13:]),
		binary.BigEndian.Uint16(d[aux1+15:]),
	}
	if gotHov != [4]uint16{52, 2, 88, 30} {
		t.Fatalf("hover_rect = %v, want [52 2 88 30]", gotHov)
	}
	// entry 2: shimmer ignores rects (UsesRects=false -> aux=0) and clips to entry 0 (group pill)
	if aux2 := binary.BigEndian.Uint16(d[2*entryBytes+21 : 2*entryBytes+23]); aux2 != 0 {
		t.Fatalf("shimmer aux = %d, want 0", aux2)
	}
	if gotClip := d[2*entryBytes+20]; gotClip != 0 {
		t.Fatalf("shimmer clip_idx = %d, want 0 (fallback group pill)", gotClip)
	}
}

func TestEncodeClipAndEase(t *testing.T) {
	s := newSet([]loaded{
		{Effect{Name: "pill"}, Decl{Stage: StageBg, HasMask: true, Params: []Param{{Name: "r", Kind: Float, N: 1}}}},
		{Effect{Name: "shimmer"}, Decl{Stage: StageFx, Params: []Param{{Name: "k", Kind: Float, N: 1}}}},
	}, nil)
	pill, _ := s.New("pill")
	shim, _ := s.New("shimmer")
	enc, err := shader.NewEncoder(make([]byte, 120*3), fieldBytes)
	if err != nil {
		t.Fatal(err)
	}
	n := encode(enc, []Entry{
		{X0: 10, X1: 100, ClipID: 7, Hover: 0.5, Press: 0.25, Eased: true, Params: pill},
		{X0: 10, X1: 100, ClipID: 7, Hover: 0.5, Press: 0.25, Eased: true, Params: shim},
		{X0: 200, X1: 300, ClipID: 8, State: Hover, Params: shim},
	})
	if n != 3 {
		t.Fatalf("encoded %d, want 3", n)
	}
	d := enc.Data()
	// entry 0 (bg): no clip, eased hover ~128, press ~64
	if d[18] != 128 || d[19] != 64 || d[20] != noClip {
		t.Fatalf("entry 0 ease/clip = %d/%d/%d", d[18], d[19], d[20])
	}
	// entry 1 (fx same clipID): binds to entry 0
	if d[entryBytes+20] != 0 {
		t.Fatalf("entry 1 clip_idx = %d, want 0", d[entryBytes+20])
	}
	// entry 2 (fx different clipID, !Eased, Hover bit set): hover=255, no clip
	if d[2*entryBytes+18] != 255 || d[2*entryBytes+19] != 0 || d[2*entryBytes+20] != noClip {
		t.Fatalf("entry 2 ease/clip = %d/%d/%d", d[2*entryBytes+18], d[2*entryBytes+19], d[2*entryBytes+20])
	}
}

func TestStageAndMaskPipeline(t *testing.T) {
	needTools(t)
	badMask := `#language slang 2026
import pawbar_v1;
struct Params { float a; };
float mask(Ctx c, Params p) { return 1.0; }
float4 draw(float4 color, Ctx c, Params p) { return color; }
`
	bgPost := `#language slang 2026
import pawbar_v1;
[Stage("bg_post")]
struct Params { [Default(0.5)] float amt; };
float4 draw(float4 color, Ctx c, Params p) {
    float4 s = c.sample_backdrop(c.px + float2(1.0, 0.0));
    return lerp(color, s, p.amt);
}
`
	res, o := install(t, append(Builtins(),
		Effect{Name: "badmask", File: "badmask.slang", Source: []byte(badMask)},
		Effect{Name: "blur", File: "blur.slang", Source: []byte(bgPost)},
	))
	if len(res.Problems) != 1 || res.Problems[0].Effect != "badmask" {
		t.Fatalf("problems = %v, want only badmask", res.Problems)
	}
	if !res.Set.Has("pill") || !res.Set.Has("segment") || !res.Set.Has("shimmer") || !res.Set.Has("blur") {
		t.Fatalf("missing expected multi-pass effects")
	}
	if !res.Set.HasBg() || res.Set.Stage("pill") != StageBg || res.Set.Stage("blur") != StageBgPost || res.Set.Stage("reveal.slide") != StageFg {
		t.Fatalf("unexpected stages: hasBg=%v pill=%s blur=%s reveal=%s",
			res.Set.HasBg(), res.Set.Stage("pill"), res.Set.Stage("blur"), res.Set.Stage("reveal.slide"))
	}
	plBytes, err := os.ReadFile(filepath.Join(o.Dir, "katnip.pipeline"))
	if err != nil {
		t.Fatal(err)
	}
	pl := string(plBytes)
	if !strings.Contains(pl, "textures a b") || !strings.Contains(pl, "pawbar_fx_bg.slang") || !strings.Contains(pl, "pawbar_fx_bg_post.slang") {
		t.Fatalf("pipeline missing multi-pass groups:\n%s", pl)
	}
}

func TestInstallTicksOnlyWithAnAnimatedEffect(t *testing.T) {
	res, o := install(t, []Effect{{Name: "spinner", File: "spinner.slang", Source: []byte(spinner)}})
	if len(res.Problems) != 0 {
		t.Fatalf("problems: %v", res.Problems)
	}
	pl, _ := os.ReadFile(filepath.Join(o.Dir, "katnip.pipeline"))
	// fg only, so a is there for the tick alone
	tick := "textures a\nstartgroup\nanimation_step 1\nanimation_start user:" + TickOn + "\nanimation_stop user:" + TickOff + "\n" +
		"viewport_pos 0 0\nviewport_size 0.05 0.1\noutput_texture a\nshaders " + ticker + "\nendgroup\n"
	if !strings.HasPrefix(string(pl), tick) {
		t.Fatalf("pipeline:\n%s\nwant it to start:\n%s", pl, tick)
	}
	if set, err := Load(o.Dir); err != nil || !set.Ticks() {
		t.Fatalf("load: %v, ticks %v", err, set.Ticks())
	}

	res, o = install(t, []Effect{{Name: "ember", File: "ember.slang", Source: []byte(ember)}})
	if len(res.Problems) != 0 {
		t.Fatalf("problems: %v", res.Problems)
	}
	pl, _ = os.ReadFile(filepath.Join(o.Dir, "katnip.pipeline"))
	if strings.Contains(string(pl), TickOn) || strings.Contains(string(pl), "textures") || res.Set.Ticks() {
		t.Fatalf("a still pipeline ticks:\n%s", pl)
	}
}
