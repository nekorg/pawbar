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
	bgPass     = "pawbar_fx_bg.slang"
	bgPostPass = "pawbar_fx_bg_post.slang"
	dispatcher = "pawbar_fx.slang"
	updater    = "pawbar_fx_update.slang"
	ticker     = "pawbar_tick.slang"
	paramsVar  = "pv1_params"
	stateVar   = "pv1_state"
	checkEntry = "pv1_check"
)

var (
	stateRe  = regexp.MustCompile(`\bstruct\s+State\b`)
	updateRe = regexp.MustCompile(`\bState\s+update\s*\(`)
	pixelsRe = regexp.MustCompile(`\bfloat4\s+pixels\s*\(`)
	maskRe   = regexp.MustCompile(`\bfloat\s+mask\s*\(`)
	rectsRe  = regexp.MustCompile(`\b(active_rect|hover_rect|has_active|has_hover)\b`)
	clockRe  = regexp.MustCompile(`\b(since|triggered|Age|pv1_\w+|data_\w+)\b`)
)

// usesClock reports whether an effect may read an age Go sends with each
// frame. another file it imports could, nobody looks in there.
func usesClock(src []byte) bool {
	imports, body := split(src)
	return len(imports) > 0 || clockRe.MatchString(body)
}

// shape is what an effect file defines besides draw: a State struct, an
// update function for it, a pixels function for per-pixel state, a mask fn,
// and whether it reads container active_rect/hover_rect.
func shape(src []byte) (state, update, pixels, hasMask, usesRects bool) {
	return stateRe.Match(src), updateRe.Match(src), pixelsRe.Match(src), maskRe.Match(src), rectsRe.Match(src)
}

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

// stubSource is the effect compiled alone, with Params and State as
// uniforms so the reflection shows their fields.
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
`, m, paramsVar)
	state, update, pixels, hasMask, _ := shape(e.Source)
	call := fmt.Sprintf("%s.draw(float4(0.0), c, %s)", m, paramsVar)
	pxCall := ""
	maskCall := ""
	if state {
		fmt.Fprintf(&b, "uniform %s.State %s;\n", m, stateVar)
		s := stateVar
		if update {
			s = fmt.Sprintf("%s.update(%s, c, %s)", m, stateVar, paramsVar)
		}
		call = fmt.Sprintf("%s.draw(float4(0.0), c, %s, %s)", m, paramsVar, s)
		if pixels {
			pxCall = fmt.Sprintf(" + %s.pixels(float4(0.0), c, %s, %s)", m, paramsVar, stateVar)
		}
		if hasMask {
			maskCall = fmt.Sprintf(" + float4(%s.mask(c, %s, %s))", m, paramsVar, stateVar)
		}
	} else {
		if pixels {
			pxCall = fmt.Sprintf(" + %s.pixels(float4(0.0), c, %s)", m, paramsVar)
		}
		if hasMask {
			maskCall = fmt.Sprintf(" + float4(%s.mask(c, %s))", m, paramsVar)
		}
	}
	fmt.Fprintf(&b, `
[shader("fragment")]
float4 %s(float4 pos: SV_Position) : SV_Target {
    Ctx c = pv1_stub(pv1_t, pv1_d);
    return %s%s%s;
}
`, checkEntry, call, pxCall, maskCall)
	return b.String()
}

var readers = map[Kind]string{Float: "pv1_float", Int: "pv1_int", Uint: "pv1_uint", Bool: "pv1_bool", Bulk: "pv1_bulk"}

// state takes 8 strip bytes a slot after the parameter block: the value Go
// has for it as a float, the sequence of Go's last write to it and the
// sequence its slot was given out at
const stateBytes = 8

// comp is component i of a field, as an expression on v
func comp(f StateField, v string, i int) string {
	if f.N == 1 {
		return v + "." + f.Name
	}
	return fmt.Sprintf("%s.%s[%d]", v, f.Name, i)
}

func num(v float64) string { return strconv.FormatFloat(v, 'g', -1, 32) }

// moduleSource is the effect as a module of the pipeline. pawbar_draw sits
// inside the namespace, so the effect's own names never need to be public.
// Effects with state get pawbar_update too, for the update pass.
func moduleSource(e Effect, d Decl) string {
	imports, body := split(e.Source)
	var b strings.Builder
	header(&b, module(e.Name), imports)
	wrapped(&b, e, body)
	b.WriteString("\nParams\npawbar_params(Ctx c, uint off) {\n    Params p;\n")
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
	b.WriteString("    return p;\n}\n")
	if len(d.State) == 0 {
		if d.Pixels {
			b.WriteString("\npublic float4\npawbar_pixels(float4 prev, Ctx c, uint off) {\n    if (c.paused)\n        return pv1_keep(prev);\n    return pv1_keep(pixels(prev, c, pawbar_params(c, off)));\n}\n")
		}
		if d.HasMask {
			b.WriteString("\npublic float\npawbar_mask(Ctx c, uint off) {\n    return saturate(mask(c, pawbar_params(c, off)));\n}\n")
		}
		b.WriteString("\npublic float4\npawbar_draw(float4 color, Ctx c, uint off) {\n    return draw(color, c, pawbar_params(c, off));\n}\n}\n")
		return b.String()
	}
	sb := d.Size()
	// the state as Go has it, for when there are no slots
	b.WriteString("\nState\npawbar_state_go(Ctx c, uint off) {\n    State s;\n")
	for _, f := range d.State {
		if f.Mode == Age {
			fmt.Fprintf(&b, "    s.%s = float(pv1_u16(c, off + %du)) / 1000.0;\n", f.Name, sb+stateBytes*f.Slot+4)
			continue
		}
		for i := range f.N {
			fmt.Fprintf(&b, "    %s = pv1_float(c, off + %du);\n", comp(f, "s", i), sb+stateBytes*(f.Slot+i))
		}
	}
	b.WriteString("    return s;\n}\n")
	// the state as the update pass left it, slot by slot
	b.WriteString("\nState\npawbar_state(Ctx c, uint off) {\n    State s = pawbar_state_go(c, off);\n    if (!pv1_has_slots(c))\n        return s;\n    if (!c.st.valid) {\n")
	for _, f := range d.State {
		if f.Mode == Age {
			fmt.Fprintf(&b, "        s.%s = 65.535;\n", f.Name)
		}
	}
	b.WriteString("        return s;\n    }\n    float3 o;\n")
	for _, f := range d.State {
		if f.Mode == Age {
			at := sb + stateBytes*f.Slot
			fmt.Fprintf(&b, "    o = pv1_slot(c, %du);\n    s.%s = pv1_stale(pv1_u16(c, off + %du), pv1_u16(c, off + %du), pv1_seq(o)) ? 65.535 : pv1_age(o);\n",
				f.Slot, f.Name, at+4, at+6)
			continue
		}
		for i := range f.N {
			k := f.Slot + i
			at := sb + stateBytes*k
			fmt.Fprintf(&b, "    o = pv1_slot(c, %du);\n    if (!pv1_stale(pv1_u16(c, off + %du), pv1_u16(c, off + %du), pv1_seq(o)))\n        %s = %s + o.x * %s;\n",
				k, at+4, at+6, comp(f, "s", i), num(f.Lo), num(f.Hi-f.Lo))
		}
	}
	b.WriteString("    return s;\n}\n")
	// the update pass for slot j: take Go's writes, ease the targets, run
	// update, and keep component j
	n := d.Slots()
	fmt.Fprintf(&b, "\npublic float4\npawbar_update(Ctx c, uint off, uint j) {\n    State s;\n    uint seq[%d];\n    float age[%d];\n    float3 o;\n    uint held, want, alloc;\n    float v;\n", n, n)
	for _, f := range d.State {
		if f.Mode == Age {
			continue
		}
		for i := range f.N {
			k := f.Slot + i
			off := sb + stateBytes*k
			fmt.Fprintf(&b, "    o = pv1_slot(c, %[1]du);\n    held = pv1_seq(o);\n    v = %[2]s + o.x * %[3]s;\n    age[%[1]d] = min(65535.0, o.z * 65535.0 + max(0.0, c.dt) * 1000.0);\n    want = pv1_u16(c, off + %[4]du);\n    alloc = pv1_u16(c, off + %[5]du);\n    if (want != held) {\n",
				k, num(f.Lo), num(f.Hi-f.Lo), off+4, off+6)
			if f.Mode == SetOnce {
				fmt.Fprintf(&b, "        bool stale = pv1_stale(want, alloc, held);\n        v = pv1_float(c, off + %du);\n        age[%d] = (stale && want == alloc) ? 65535.0 : 0.0;\n", off, k)
			} else {
				fmt.Fprintf(&b, "        bool stale = pv1_stale(want, alloc, held);\n        if (stale)\n            v = pv1_float(c, off + %du);\n        age[%d] = (stale && want == alloc) ? 65535.0 : 0.0;\n", off, k)
			}
			fmt.Fprintf(&b, "        held = want;\n    }\n")
			if f.Mode == Target {
				fmt.Fprintf(&b, "    v = pv1_ease(v, pv1_float(c, off + %du), c.dt, %s, %s, %s);\n", off, num(float64(f.Half)), num(f.Lo), num(f.Hi))
			}
			fmt.Fprintf(&b, "    %s = v;\n    seq[%d] = held;\n", comp(f, "s", i), k)
		}
	}
	for _, f := range d.State {
		if f.Mode == Age {
			fmt.Fprintf(&b, "    s.%s = age[%d] / 1000.0;\n", f.Name, f.Slot)
		}
	}
	if d.Update {
		b.WriteString("    if (!c.paused)\n        s = update(s, c, pawbar_params(c, off));\n")
	}
	b.WriteString("    switch (j) {\n")
	for _, f := range d.State {
		if f.Mode == Age {
			continue
		}
		for i := range f.N {
			k := f.Slot + i
			fmt.Fprintf(&b, "    case %du:\n        return pv1_slot_texel(%s, %s, %s, seq[%d], age[%d]);\n", k, comp(f, "s", i), num(f.Lo), num(f.Hi), k, k)
		}
	}
	b.WriteString("    default:\n        return float4(0.0, 0.0, 0.0, 1.0);\n    }\n}\n")
	if d.Pixels {
		b.WriteString("\npublic float4\npawbar_pixels(float4 prev, Ctx c, uint off) {\n    if (c.paused)\n        return pv1_keep(prev);\n    return pv1_keep(pixels(prev, c, pawbar_params(c, off), pawbar_state(c, off)));\n}\n")
	}
	if d.HasMask {
		b.WriteString("\npublic float\npawbar_mask(Ctx c, uint off) {\n    return saturate(mask(c, pawbar_params(c, off), pawbar_state(c, off)));\n}\n")
	}
	b.WriteString("\npublic float4\npawbar_draw(float4 color, Ctx c, uint off) {\n    return draw(color, c, pawbar_params(c, off), pawbar_state(c, off));\n}\n}\n")
	return b.String()
}

// historyKeep is how much of the history image a frame keeps. The step is
// capped: after an idle second the first frame would drop the image whole.
func historyKeep(half int) string {
	return fmt.Sprintf("exp2(-min(d.time_since_last_render, 0.05) * 1000.0 / %s)", num(float64(half)))
}

// updateSource is the shader of the update pass. It writes texture a, which
// katnip's copy group puts into persist: the history image, the slots of
// every module with state, and the store's own texels. history is the half
// life of the image in ms, 0 to leave it alone.
func updateSource(effects []loaded, history int) string {
	var b strings.Builder
	var mods []string
	hasSlots, hasPixels := false, false
	for _, l := range effects {
		st := len(l.Decl.State) > 0
		px := l.Decl.Pixels
		if st || px {
			mods = append(mods, module(l.Name))
		}
		hasSlots = hasSlots || st
		hasPixels = hasPixels || px
	}
	header(&b, "", append(mods, "store"))
	b.WriteString(`
public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f = pv1_open(t, d);
    StoreTexel x = store_texel(f.st, t, d);
`)
	if hasPixels {
		b.WriteString(`    if (x.kind == STORE_IMAGE) {
        float4 prev = pv1_pixels_prev(f.st, t);
        for (uint k = f.count; k > 0u; k--) {
            uint i = k - 1u;
            Pv1Entry e = pv1_entry(f, i);
            e.c.px = float2(float(x.c.x) + 0.5, float(x.c.y) * 2.0 + 1.0 + f.s.origin.y);
            switch (e.effect) {
`)
		for i, l := range effects {
			if l.Decl.Pixels {
				fmt.Fprintf(&b, "            case %du:\n                if (pv1_inside_x(e, %d.0))\n                    return %s.pawbar_pixels(prev, e.c, e.params);\n                break;\n", i+1, l.Decl.Margin, module(l.Name))
			}
		}
		b.WriteString("            default:\n                break;\n            }\n        }\n")
		if history > 0 {
			fmt.Fprintf(&b, "        return store_history(f.st, x, t, d, %s);\n", historyKeep(history))
		} else {
			b.WriteString("        return store_update(f.st, x, t, d);\n")
		}
		b.WriteString("    }\n")
	} else if history > 0 {
		fmt.Fprintf(&b, "    if (x.kind == STORE_IMAGE)\n        return store_history(f.st, x, t, d, %s);\n", historyKeep(history))
	}
	if hasSlots {
		b.WriteString(`    if (x.kind == STORE_SLOT) {
        for (uint i = 0u; i < f.count; i++) {
            Pv1Entry e = pv1_entry(f, i);
            if (e.c.slots == NO_SLOTS || x.index < e.c.slots)
                continue;
            uint j = x.index - e.c.slots;
            switch (e.effect) {
`)
		for i, l := range effects {
			if len(l.Decl.State) > 0 {
				fmt.Fprintf(&b, "            case %du:\n                if (j < %du)\n                    return %s.pawbar_update(e.c, e.params, j);\n                break;\n", i+1, l.Decl.Slots(), module(l.Name))
			}
		}
		b.WriteString("            default:\n                break;\n            }\n        }\n    }\n")
	}
	b.WriteString("    return store_update(f.st, x, t, d);\n}\n")
	return b.String()
}

// linkUpdateSource is the update pass of just this effect, see linkSource
func linkUpdateSource(l loaded) string {
	return updateSource([]loaded{l}, l.Decl.History) + entrySource
}

const entrySource = `
uniform KittyTextures pv1_t;
uniform KittyCustomShaderData pv1_d;

[shader("fragment")]
float4 ` + checkEntry + `(float4 pos: SV_Position) : SV_Target {
    return fragment_main(float4(0.0), pv1_t, pv1_d);
}
`

// linkSource is a pipeline of just this effect behind an entry point, for
// linking at kitty's profile the way kitty does
func linkSource(l loaded) string {
	st := l.Decl.EffectiveStage()
	return dispatcherSource([]loaded{l}, st == StageBg, st == StageBgPost) + entrySource
}

func linkBgSource(l loaded) string {
	return bgSource([]loaded{l}) + entrySource
}

func linkBgPostSource(l loaded) string {
	return bgPostSource([]loaded{l}) + entrySource
}

// bgSource runs all [Stage("bg")] effects into texture a, starting from the bar's
// base background color * bg_alpha in premultiplied linear rgba.
func bgSource(effects []loaded) string {
	var b strings.Builder
	var mods []string
	for _, l := range effects {
		if l.Decl.EffectiveStage() == StageBg {
			mods = append(mods, module(l.Name))
		}
	}
	header(&b, "", mods)
	b.WriteString(`
public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f = pv1_open(t, d);
    if (!f.s.ok || !f.bg_active)
        return float4(0.0);
    float4 out_c = float4(d.active_window_background.rgb * f.bg_alpha, f.bg_alpha);
    for (uint i = 0u; i < f.count; i++) {
        Pv1Entry e = pv1_entry(f, i);
        switch (e.effect) {
`)
	for i, l := range effects {
		if l.Decl.EffectiveStage() != StageBg {
			continue
		}
		if l.Decl.UsesRects {
			fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0)) {\n                e.c = pv1_load_rects(f, e.c, e.aux);\n                out_c = %s.pawbar_draw(out_c, e.c, e.params);\n            }\n            break;\n",
				i+1, l.Decl.Margin, module(l.Name))
		} else {
			fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0))\n                out_c = %s.pawbar_draw(out_c, e.c, e.params);\n            break;\n",
				i+1, l.Decl.Margin, module(l.Name))
		}
	}
	b.WriteString("        default:\n            break;\n        }\n    }\n    return pv1_unpremul(out_c);\n}\n")
	return b.String()
}

// bgPostSource runs all [Stage("bg_post")] effects reading texture a and writing texture b.
func bgPostSource(effects []loaded) string {
	var b strings.Builder
	var mods []string
	for _, l := range effects {
		if l.Decl.EffectiveStage() == StageBgPost {
			mods = append(mods, module(l.Name))
		}
	}
	header(&b, "", mods)
	b.WriteString(`
public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f = pv1_open(t, d);
    if (!f.s.ok || !f.bg_active)
        return float4(0.0);
    float4 out_c = t.a.Sample(t.pos);
    for (uint i = 0u; i < f.count; i++) {
        Pv1Entry e = pv1_entry(f, i);
        e.c.bd_tex = 1u;
        e.c.backdrop = out_c;
        switch (e.effect) {
`)
	for i, l := range effects {
		if l.Decl.EffectiveStage() != StageBgPost {
			continue
		}
		if l.Decl.UsesRects {
			fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0)) {\n                e.c = pv1_load_rects(f, e.c, e.aux);\n                out_c = %s.pawbar_draw(out_c, e.c, e.params);\n            }\n            break;\n",
				i+1, l.Decl.Margin, module(l.Name))
		} else {
			fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0))\n                out_c = %s.pawbar_draw(out_c, e.c, e.params);\n            break;\n",
				i+1, l.Decl.Margin, module(l.Name))
		}
	}
	b.WriteString("        default:\n            break;\n        }\n    }\n    return pv1_unpremul(out_c);\n}\n")
	return b.String()
}

// dispatcherSource is the final composite + fx + fg pass writing to screen.
func dispatcherSource(effects []loaded, hasBg, hasBgPost bool) string {
	var b strings.Builder
	var mods []string
	hasMask := false
	maxFxMargin := 0
	for _, l := range effects {
		st := l.Decl.EffectiveStage()
		if st == StageFx || st == StageFg || l.Decl.HasMask {
			mods = append(mods, module(l.Name))
		}
		hasMask = hasMask || l.Decl.HasMask
		if st == StageFx && l.Decl.Margin > maxFxMargin {
			maxFxMargin = l.Decl.Margin
		}
	}
	header(&b, "", mods)
	if hasMask {
		b.WriteString("\nfloat\npv1_eval_mask(Pv1Entry m) {\n    switch (m.effect) {\n")
		for i, l := range effects {
			if !l.Decl.HasMask {
				continue
			}
			fmt.Fprintf(&b, "    case %du:\n        return pv1_inside(m, %d.0) ? %s.pawbar_mask(m.c, m.params) : 0.0;\n",
				i+1, l.Decl.Margin, module(l.Name))
		}
		b.WriteString("    default:\n        return 1.0;\n    }\n}\n")
	}
	bdTex := 0
	if hasBgPost {
		bdTex = 2
	} else if hasBg {
		bdTex = 1
	}
	b.WriteString(`
public float4
fragment_main(float4 color, KittyTextures t, KittyCustomShaderData d) {
    Pv1Frame f = pv1_open(t, d);
    if (!f.s.ok)
        return color;
    float4 fg = pv1_fg_premul(f);
    float4 bd = float4(0.0);
    uint bd_tex = 0u;
`)
	switch bdTex {
	case 2:
		b.WriteString("    if (f.bg_active) {\n        bd = t.b.Sample(t.pos);\n        bd_tex = 2u;\n    }\n")
	case 1:
		b.WriteString("    if (f.bg_active) {\n        bd = t.a.Sample(t.pos);\n        bd_tex = 1u;\n    }\n")
	}
	b.WriteString("    float4 out_c = f.bg_active ? (fg + bd * (1.0 - fg.a)) : fg;\n")
	b.WriteString(`    for (uint i = 0u; i < f.count; i++) {
        Pv1Entry e = pv1_entry(f, i);
        e.c.backdrop = bd;
        e.c.bd_tex = bd_tex;
`)
	if hasMask {
		fmt.Fprintf(&b, "        if (e.clip_idx != NO_CLIP && e.clip_idx < f.count && pv1_inside(e, %d.0))\n            e.c.clip = pv1_eval_mask(pv1_entry(f, e.clip_idx));\n", maxFxMargin)
	}
	b.WriteString("        switch (e.effect) {\n")
	for i, l := range effects {
		st := l.Decl.EffectiveStage()
		if st != StageFx && st != StageFg {
			continue
		}
		if l.Decl.UsesRects {
			fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0)) {\n                e.c = pv1_load_rects(f, e.c, e.aux);\n                out_c = %s.pawbar_draw(out_c, e.c, e.params);\n            }\n            break;\n",
				i+1, l.Decl.Margin, module(l.Name))
		} else {
			fmt.Fprintf(&b, "        case %du:\n            if (pv1_inside(e, %d.0))\n                out_c = %s.pawbar_draw(out_c, e.c, e.params);\n            break;\n",
				i+1, l.Decl.Margin, module(l.Name))
		}
	}
	b.WriteString("        default:\n            break;\n        }\n    }\n    return pv1_unpremul(out_c);\n}\n")
	return b.String()
}
