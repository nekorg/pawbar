package module

import (
	"slices"
	"strings"
	"testing"
	"time"

	"go.rockorager.dev/vaxis"
	"gopkg.in/yaml.v3"
)

func TestFormatInlineRichMarkup(t *testing.T) {
	f := MustFormat("[@accent bold]{icon}[/] {vol}[dim]%[/]")
	parts, err := f.RenderParts(0, P{"icon": "V", "vol": 68})
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{Text: "V", Style: StyleDelta{Fg: "@accent", AttrSet: DeltaBold, AttrVal: DeltaBold}},
		{Text: " 68"},
		{Text: "%", Style: StyleDelta{AttrSet: DeltaDim, AttrVal: DeltaDim}},
	}
	if !slices.Equal(parts, want) {
		t.Fatalf("got %#v\nwant %#v", parts, want)
	}
}

func TestFormatInlineMarkupNoInjectionOnDynamicValues(t *testing.T) {
	f := MustFormat("[bold]{title~2}[/]")
	parts, err := f.RenderParts(0, P{"title": "[WIP] [red]Broken[/] App"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{
			Text:   "[WIP] [red]Broken[/] App",
			Shrink: 2,
			Style:  StyleDelta{AttrSet: DeltaBold, AttrVal: DeltaBold},
		},
	}
	if !slices.Equal(parts, want) {
		t.Fatalf("got %#v\nwant %#v", parts, want)
	}
}

func TestFormatInlineNestedAndEscapes(t *testing.T) {
	f := MustFormat("[[ok]] [#ff0000 bold]A[italic on #112233]B[/]C[/all]D")
	parts, err := f.RenderParts(0, P{})
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{Text: "[ok] "},
		{Text: "A", Style: StyleDelta{Fg: "#ff0000", AttrSet: DeltaBold, AttrVal: DeltaBold}},
		{Text: "B", Style: StyleDelta{Fg: "#ff0000", Bg: "#112233", AttrSet: DeltaBold | DeltaItalic, AttrVal: DeltaBold | DeltaItalic}},
		{Text: "C", Style: StyleDelta{Fg: "#ff0000", AttrSet: DeltaBold, AttrVal: DeltaBold}},
		{Text: "D"},
	}
	if !slices.Equal(parts, want) {
		t.Fatalf("got %#v\nwant %#v", parts, want)
	}
}

func TestFormatInlineCompileErrors(t *testing.T) {
	for _, bad := range []string{
		"[unclosed",
		"dangling]",
		"[]",
		"[notatoken]",
		"[on]",
		"[on notacolor]",
		"[bg:notacolor]",
	} {
		if _, err := CompileFormat(bad); err == nil {
			t.Errorf("%q should fail to compile", bad)
		}
	}
}

func TestStyleDeltaApplyWithVars(t *testing.T) {
	vars := map[string]string{
		"accent":  "#89b4fa",
		"primary": "@accent",
		"surface": "#313244",
	}
	base := vaxis.Style{
		Foreground: vaxis.HexColor(0xcdd6f4),
		Attribute:  vaxis.AttrBold,
	}
	d, err := ParseStyleDelta("@primary bg:@surface nobold italic underline")
	if err != nil {
		t.Fatal(err)
	}
	got := d.Apply(base, vars)
	if got.Foreground != vaxis.HexColor(0x89b4fa) {
		t.Errorf("fg = %v, want #89b4fa", got.Foreground)
	}
	if got.Background != vaxis.HexColor(0x313244) {
		t.Errorf("bg = %v, want #313244", got.Background)
	}
	if got.Attribute&vaxis.AttrBold != 0 {
		t.Error("expected bold cleared")
	}
	if got.Attribute&vaxis.AttrItalic == 0 {
		t.Error("expected italic set")
	}
	if got.UnderlineStyle != vaxis.UnderlineSingle {
		t.Errorf("underline = %v, want single", got.UnderlineStyle)
	}
}

func TestTemplateStyleAndShrinkNesting(t *testing.T) {
	cases := []struct {
		name string
		tmpl string
		want []Part
	}{
		{
			name: "style wraps shrink",
			tmpl: `{{ style "@accent bold" (shrink 2 .title) }}`,
			want: []Part{{
				Text:   "Song",
				Shrink: 2,
				Style:  StyleDelta{Fg: "@accent", AttrSet: DeltaBold, AttrVal: DeltaBold},
			}},
		},
		{
			name: "shrink wraps style",
			tmpl: `{{ shrink 2 (style "@accent bold" .title) }}`,
			want: []Part{{
				Text:   "Song",
				Shrink: 2,
				Style:  StyleDelta{Fg: "@accent", AttrSet: DeltaBold, AttrVal: DeltaBold},
			}},
		},
		{
			name: "nested style calls",
			tmpl: `{{ style "bold" (printf "%s %s" .a (style "@red" .b)) }}`,
			want: []Part{
				{Text: "hi ", Style: StyleDelta{AttrSet: DeltaBold, AttrVal: DeltaBold}},
				{Text: "there", Style: StyleDelta{Fg: "@red", AttrSet: DeltaBold, AttrVal: DeltaBold}},
			},
		},
	}
	data := P{"title": "Song", "a": "hi", "b": "there"}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := MustTemplate(c.tmpl).RenderParts(0, data)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %#v\nwant %#v", got, c.want)
			}
		})
	}
}

func TestSproutPureRegistriesLoadedAndUnsafeExcluded(t *testing.T) {
	// pure sprout helpers work in pipelines
	tpl := MustTemplate(`{{ .title | regexReplaceAll " - Firefox$" "" | toUpper | trim }} {{ add 2 3 }}`)
	got, err := tpl.Render(P{"title": "  pawbar - Firefox"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "PAWBAR 5" {
		t.Fatalf("got %q, want %q", got, "PAWBAR 5")
	}

	// unsafe OS/env/network/filesystem functions must not be present
	for _, banned := range []string{"env", "expandenv", "osBase", "osDir", "readFile", "getHostByName", "genPrivateKey"} {
		if _, exists := templateFuncs[banned]; exists {
			t.Errorf("unsafe sprout function %q must not be registered", banned)
		}
	}

	// go text/template built-ins (notably slice) must never be shadowed by sprout
	for name := range goTemplateBuiltins {
		if _, exists := templateFuncs[name]; exists {
			t.Errorf("go template builtin %q must not be shadowed in templateFuncs", name)
		}
	}

	// recursive string slicing template (go stdlib slice syntax) must still work
	trimTpl := MustTemplate(`{{define "trimSuffix"}}{{if and (ne . "") (ne . " - Firefox")}}{{slice . 0 1}}{{template "trimSuffix" (slice . 1)}}{{end}}{{end}}{{template "trimSuffix" .title}}`)
	trimmed, err := trimTpl.Render(P{"title": "Docs - Firefox"})
	if err != nil {
		t.Fatalf("trimSuffix failed: %v", err)
	}
	if trimmed != "Docs" {
		t.Fatalf("got %q, want %q", trimmed, "Docs")
	}
}

func TestTooltipYAMLAndRender(t *testing.T) {
	var blk Block
	src := `
format: "{vol}%"
tooltip:
  format: "[@blue bold]Volume[/]\n[dim]{vol}% on {sink}[/]"
  delay: 150ms
  max_width: 32
  padding: [1, 2]
  fg: "#cdd6f4"
  bg: "#11111b"
  opacity: 0.92
`
	if err := yaml.Unmarshal([]byte(src), &blk); err != nil {
		t.Fatal(err)
	}
	if blk.Tooltip == nil {
		t.Fatal("expected tooltip decoded")
	}
	tip, err := RenderTooltip(blk.Tooltip, P{"vol": 68, "sink": "Headphones"}, map[string]string{"blue": "#89b4fa"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tip.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(tip.Lines))
	}
	if tip.Lines[0][0].Text != "Volume" || vaxis.Color(tip.Lines[0][0].Fg) != vaxis.HexColor(0x89b4fa) {
		t.Errorf("line 0 = %#v", tip.Lines[0])
	}
	if tip.Lines[1][0].Text != "68% on Headphones" || tip.Lines[1][0].Attr&uint8(vaxis.AttrDim) == 0 {
		t.Errorf("line 1 = %#v", tip.Lines[1])
	}
	if tip.Delay != 150*time.Millisecond || tip.MaxWidth != 32 || tip.PadX != 2 || tip.PadY != 1 {
		t.Errorf("unexpected dims/delay: %+v", tip)
	}
	if !tip.HasBg || tip.Bg != 0x11111b || !tip.HasOpacity || tip.Opacity != 0.92 {
		t.Errorf("unexpected style: %+v", tip)
	}

	// false clears an inherited tooltip via Block.Over
	var clearBlk Block
	if err := yaml.Unmarshal([]byte("tooltip: false\n"), &clearBlk); err != nil {
		t.Fatal(err)
	}
	merged := clearBlk.Over(blk)
	if merged.Tooltip != nil {
		t.Errorf("expected tooltip cleared, got %+v", merged.Tooltip)
	}

	// shorthand string format
	var shortBlk Block
	if err := yaml.Unmarshal([]byte("tooltip: \"hi {name}\"\n"), &shortBlk); err != nil {
		t.Fatal(err)
	}
	shortTip, err := RenderTooltip(shortBlk.Tooltip, P{"name": "world"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(shortTip.Lines) != 1 || shortTip.Lines[0][0].Text != "hi world" {
		t.Errorf("shorthand tip = %#v", shortTip.Lines)
	}
	if strings.Contains(shortTip.Lines[0][0].Text, "\x00") {
		t.Error("unexpected NUL")
	}
}
