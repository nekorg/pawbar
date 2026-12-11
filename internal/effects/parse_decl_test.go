package effects

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/nekorg/katnip/shader"
)

func declEqual(a, b Decl) bool {
	if a.Margin != b.Margin || a.Stage != b.Stage || a.HasMask != b.HasMask ||
		a.UsesRects != b.UsesRects || a.Animated != b.Animated || a.Trigger != b.Trigger ||
		a.Update != b.Update || a.Settle != b.Settle || a.History != b.History || a.Pixels != b.Pixels {
		return false
	}
	if len(a.Params) != len(b.Params) || len(a.State) != len(b.State) {
		return false
	}
	feq := func(x, y float64) bool {
		return math.Abs(float64(float32(x))-float64(float32(y))) <= 1e-6
	}
	for i := range a.Params {
		pa, pb := a.Params[i], b.Params[i]
		if pa.Name != pb.Name || pa.Kind != pb.Kind || pa.N != pb.N ||
			!feq(pa.Default, pb.Default) || pa.Color != pb.Color ||
			!feq(pa.Lo, pb.Lo) || !feq(pa.Hi, pb.Hi) ||
			pa.Max != pb.Max || pa.Offset != pb.Offset {
			return false
		}
	}
	for i := range a.State {
		sa, sb := a.State[i], b.State[i]
		if sa.Name != sb.Name || sa.N != sb.N || sa.Mode != sb.Mode ||
			sa.AgeOf != sb.AgeOf || sa.Half != sb.Half ||
			!feq(sa.Default, sb.Default) || !feq(sa.Lo, sb.Lo) || !feq(sa.Hi, sb.Hi) ||
			sa.Slot != sb.Slot {
			return false
		}
	}
	return true
}

func TestBuiltinDeclsAndFastParserMatchReflect(t *testing.T) {
	needTools(t)
	c, err := shader.NewChecker(filepath.Join(t.TempDir(), "lib"), "", map[string][]byte{library: librarySource})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	builtins := Builtins()
	if len(builtins) != len(staticBuiltins) {
		t.Fatalf("staticBuiltins has %d entries, Builtins() has %d", len(staticBuiltins), len(builtins))
	}
	for _, e := range builtins {
		bd, ok := builtinDecl(e.Name, e.Source)
		if !ok {
			t.Fatalf("%s: builtinDecl missed (sha256 out of sync?)", e.Name)
		}
		fd, ferr, fok := parseDeclFast(e.Source)
		if !fok || ferr != nil {
			t.Fatalf("%s: parseDeclFast ok=%v err=%v", e.Name, fok, ferr)
		}
		m := module(e.Name)
		refl, err := c.Reflect("chk_"+m+".slang", []byte(stubSource(e)), checkEntry)
		if err != nil {
			t.Fatalf("%s: reflect: %v", e.Name, err)
		}
		_, update, pixels, hasMask, usesRects := shape(e.Source)
		rd, err := parseDecl(refl, paramsVar, stateVar, update, pixels, hasMask)
		if err != nil {
			t.Fatalf("%s: parseDecl: %v", e.Name, err)
		}
		rd.UsesRects = usesRects
		if !declEqual(bd, rd) {
			t.Errorf("%s: builtinDecl mismatch\ngot:  %+v\nwant: %+v", e.Name, bd, rd)
		}
		if !declEqual(fd, rd) {
			t.Errorf("%s: parseDeclFast mismatch\ngot:  %+v\nwant: %+v", e.Name, fd, rd)
		}
	}
}

func TestFastParserFallbackOnPreproc(t *testing.T) {
	needTools(t)
	src := `#language slang 2026
import pawbar_v1;
#define MY_TYPE float2
struct Params {
    [Default(0.5)] MY_TYPE v;
};
float4 draw(float4 color, Ctx c, Params p) {
    return color * p.v.x;
}
`
	if _, _, ok := parseDeclFast([]byte(src)); ok {
		t.Fatal("parseDeclFast should fall back on #define")
	}
	res, _ := install(t, []Effect{{Name: "macro", File: "macro.slang", Source: []byte(src)}})
	if len(res.Problems) != 0 || !res.Set.Has("macro") {
		t.Fatalf("install macro: %v", res.Problems)
	}
	d := res.Set.effects[res.Set.ids["macro"]-1].Decl
	if len(d.Params) != 1 || d.Params[0].Kind != Float || d.Params[0].N != 2 || d.Params[0].Default != 0.5 {
		t.Fatalf("macro decl = %+v", d)
	}
}

func TestInstallWritesPrecompiledModules(t *testing.T) {
	needTools(t)
	o := Options{Dir: filepath.Join(t.TempDir(), "fx"), Cache: filepath.Join(t.TempDir(), "cache"), Persist: true}
	res, err := Install(o, Builtins())
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("install: %v %v", err, res.Problems)
	}
	for _, want := range []string{"strip.slang-module", "store.slang-module", "pawbar_v1.slang-module", "fx_glow.slang-module", "fx_pill.slang-module"} {
		fi, err := os.Stat(filepath.Join(o.Dir, want))
		if err != nil || fi.Size() == 0 {
			t.Errorf("missing precompiled module %s: %v", want, err)
		}
	}
}
