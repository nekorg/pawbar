package effects

import (
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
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
	})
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
	g.Set("amount", 3)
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
	g.Set("amount", 0.5)
	m, _ := s.New("mix")
	n := encode(enc, []Entry{
		{X0: 10, X1: 50, State: Hover, Since: 1500 * time.Millisecond, Params: g},
		{X0: 1, X1: 2},
		{X0: 60, X1: 90, Params: m},
	})
	if n != 2 {
		t.Fatalf("encoded %d, want the two with effects", n)
	}
	f, d := enc.Fields(), enc.Data()
	if f[0] != format || f[1] != 2 {
		t.Fatalf("fields % x", f[:2])
	}
	want := []byte{0, 10, 0, 50, 1, Hover, 0x05, 0xdc, 0, 24, 0, 0}
	if string(d[:12]) != string(want) {
		t.Fatalf("entry 0 % x, want % x", d[:12], want)
	}
	if d[16] != 2 || binary.BigEndian.Uint16(d[20:]) != 28 || f32(d, 24) != 0.5 {
		t.Fatalf("entry 1 or glow's block: % x", d[12:28])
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
	for _, f := range []string{module("glow"), module("ember"), "pawbar_fx"} {
		src, err := os.ReadFile(filepath.Join(o.Dir, f+".slang"))
		if err != nil {
			t.Fatal(err)
		}
		if f == "pawbar_fx" {
			// the fx modules have to sit next to it
			for _, m := range []string{module("glow"), module("ember")} {
				b, _ := os.ReadFile(filepath.Join(o.Dir, m+".slang"))
				if err := c.Module(m+".slang", b); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := c.Module(f+".slang", src); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	loaded, err := Load(o.Dir)
	if err != nil || loaded.ids["ember"] != res.Set.ids["ember"] || !loaded.Has("glow") {
		t.Fatalf("manifest: %v %v", err, loaded)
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
