package effects

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Effect is one effect file.
type Effect struct {
	// Name is how configs and modules refer to it: "glow", or "mpris.wave"
	// for one a module ships
	Name string
	// File names the source in error messages
	File   string
	Source []byte
}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)?$`)

// ValidName reports whether name can name an effect: lower case words with
// underscores, optionally behind one "owner." prefix.
func ValidName(name string) bool {
	return nameRe.MatchString(name) && !strings.Contains(name, "__") && len(name) <= 64
}

// module is the slang module and namespace the effect lives in. "__" cannot
// appear in a valid name, so "." maps to it without clashing.
func module(name string) string {
	return "fx_" + strings.ReplaceAll(name, ".", "__")
}

const (
	library    = "pawbar_v1.slang"
	dispatcher = "pawbar_fx.slang"
	paramsVar  = "pv1_params"
	checkEntry = "pv1_check"
)

// imports every generated file starts with, effects may name them too
var baseImports = []string{"kitty_custom_shader_types", "strip", "pawbar_v1"}

var (
	importRe   = regexp.MustCompile(`^\s*import\s+([A-Za-z_][A-Za-z0-9_.]*)\s*;\s*(//.*)?$`)
	languageRe = regexp.MustCompile(`^\s*#language\b`)
)

// split takes the imports and the #language line out of src so the rest can
// go inside a namespace. They become blank lines, which keeps slangc's line
// numbers right under #line 1.
func split(src []byte) (imports []string, body string) {
	lines := strings.Split(string(src), "\n")
	for i, l := range lines {
		if m := importRe.FindStringSubmatch(l); m != nil {
			if !slices.Contains(baseImports, m[1]) && !slices.Contains(imports, m[1]) {
				imports = append(imports, m[1])
			}
			lines[i] = ""
		} else if languageRe.MatchString(l) {
			lines[i] = ""
		}
	}
	return imports, strings.Join(lines, "\n")
}

// header starts a generated file, a module when mod is set
func header(b *strings.Builder, mod string, imports []string) {
	b.WriteString("#language slang 2026\n")
	if mod != "" {
		b.WriteString("module " + mod + ";\n")
	}
	for _, m := range append(slices.Clone(baseImports), imports...) {
		fmt.Fprintf(b, "import %s;\n", m)
	}
}

// wrapped is the effect inside its namespace, with slangc pointed at the
// user's file for errors
func wrapped(b *strings.Builder, e Effect, body string) {
	fmt.Fprintf(b, "\nnamespace %s {\n#line 1 %s\n%s\n#line default\n", module(e.Name), strconv.Quote(e.File), body)
}

// stubSource is the effect compiled alone, with Params as a uniform so the
// reflection shows its fields.
func stubSource(e Effect) string {
	imports, body := split(e.Source)
	var b strings.Builder
	header(&b, "", imports)
	wrapped(&b, e, body)
	m := module(e.Name)
	fmt.Fprintf(&b, `}

uniform KittyTextures pv1_t;
uniform KittyCustomShaderData pv1_d;
uniform %[1]s.Params %[2]s;

[shader("fragment")]
float4 %[3]s(float4 pos: SV_Position) : SV_Target {
    return %[1]s.draw(float4(0.0), pv1_stub(pv1_t, pv1_d), %[2]s);
}
`, m, paramsVar, checkEntry)
	return b.String()
}

var readers = map[Kind]string{Float: "pv1_float", Int: "pv1_int", Uint: "pv1_uint", Bool: "pv1_bool", Bulk: "pv1_bulk"}

// moduleSource is the effect as a module of the pipeline. pawbar_draw sits
// inside the namespace, so the effect's own names never need to be public.
func moduleSource(e Effect, d Decl) string {
	imports, body := split(e.Source)
	var b strings.Builder
	header(&b, module(e.Name), imports)
	wrapped(&b, e, body)
	b.WriteString("\npublic float4\npawbar_draw(float4 color, Ctx c, uint off) {\n    Params p;\n")
	for _, p := range d.Params {
		r := readers[p.Kind]
		if p.N == 1 {
			fmt.Fprintf(&b, "    p.%s = %s(c, off + %du);\n", p.Name, r, p.Offset)
			continue
		}
		parts := make([]string, p.N)
		for i := range parts {
			parts[i] = fmt.Sprintf("%s(c, off + %du)", r, p.Offset+4*i)
		}
		fmt.Fprintf(&b, "    p.%s = %s%d(%s);\n", p.Name, p.Kind, p.N, strings.Join(parts, ", "))
	}
	b.WriteString("    return draw(color, c, p);\n}\n}\n")
	return b.String()
}

// linkSource is a pipeline of just this effect behind an entry point, for
// linking at kitty's profile the way kitty does
func linkSource(l loaded) string {
	return dispatcherSource([]loaded{l}) + fmt.Sprintf(`
uniform KittyTextures pv1_t;
uniform KittyCustomShaderData pv1_d;

[shader("fragment")]
float4 %s(float4 pos: SV_Position) : SV_Target {
    return fragment_main(float4(0.0), pv1_t, pv1_d);
}
`, checkEntry)
}

// dispatcherSource is the pipeline's one shader: for every entry in the
// strip's module table it runs that entry's effect, in table order, on the
// pixels in reach. ids are 1 based positions in effects.
func dispatcherSource(effects []loaded) string {
	var b strings.Builder
	mods := make([]string, len(effects))
	for i, l := range effects {
		mods[i] = module(l.Name)
	}
	header(&b, "", mods)
	b.WriteString(`
public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f = pv1_open(t, d);
    if (!f.s.ok)
        return color;
    color = strip_hide(f.s, color, t, d);
    for (uint i = 0u; i < f.count; i++) {
        Pv1Entry e = pv1_entry(f, i);
        switch (e.effect) {
`)
	for i, l := range effects {
		fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0))\n                color = %s.pawbar_draw(color, e.c, e.params);\n            break;\n",
			i+1, l.Decl.Margin, module(l.Name))
	}
	b.WriteString("        default:\n            break;\n        }\n    }\n    return color;\n}\n")
	return b.String()
}
