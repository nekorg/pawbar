// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package sdk

import (
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const docsDir = "../docs/docs/"

// entry is what gets one heading, or one row of a table. names are
// Receiver.name.
type entry struct{ py, golang []string }

func both(py string, golang ...string) entry { return entry{strings.Fields(py), golang} }

type section struct {
	title, intro string
	// callbacks are registered, values go into a table
	callbacks, values bool
	entries           []entry
}

// the text comes from the comments in the SDKs, this is only the order. The
// intros are written for python.
var reference = []section{
	{title: "Bar", entries: []entry{both("Bar", "New"), both("Bar.run", "Bar.Run")}},
	{
		title:     "Registered functions",
		callbacks: true,
		intro:     "All of them are optional. They're called one after another, never at the same time.",
		entries: []entry{
			both("Bar.init", "Bar.Init"), both("Bar.verb", "Bar.Verb"), both("Bar.every", "Bar.Every", "Bar.EveryOption"),
			both("Bar.render", "Bar.Render"), both("Bar.render_each", "Bar.RenderEach"),
			both("Bar.picked", "Bar.Picked"), both("Bar.load", "Bar.Load"),
			both("Bar.hover", "Bar.Hover"), both("Bar.mouse", "Bar.Mouse"),
			both("Bar.options_changed", "Bar.OptionsChanged"), both("Bar.monitors_changed", "Bar.MonitorsChanged"),
			both("Bar.wake", "Bar.Wake"), both("Bar.stop", "Bar.Stop"),
		},
	},
	{
		title:  "Options and monitors",
		values: true,
		entries: []entry{
			both("Bar.options", "Bar.Options"), both("Bar.monitors", "Bar.Monitors"),
		},
	},
	{
		title:  "Reading options",
		values: true,
		intro:  "Each [type](/docs/plugin-yaml#options) of option has a method.",
		entries: []entry{
			both("", "Options.String"), both("", "Options.Int"), both("", "Options.Float"),
			both("", "Options.Bool"), both("", "Options.Duration"), both("", "Options.Strings"),
		},
	},
	{
		title: "Functions",
		entries: []entry{
			both("Bar.do", "Bar.Do"), both("Bar.background"), both("Bar.error", "Bar.Error"),
			both("Bar.trigger", "Bar.Trigger"), both("Bar.log"),
		},
	},
	{
		title: "Menus",
		intro: "`v` is the [`Verb`](#verb) that is passed to the function of the verb. [Plugin menus](/docs/plugin-menus)\n" +
			"has examples.",
		entries: []entry{
			both("Verb.menu", "Verb.Menu"), both("Verb.draw", "Verb.Draw"),
		},
	},
	{
		title:   "Menu",
		values:  true,
		intro:   "The menu is returned by `v.menu`.",
		entries: []entry{both("Menu.closed", "Menu.Closed")},
	},
	{entries: []entry{both("Menu.update", "Menu.Update"), both("Menu.close", "Menu.Close")}},
	{
		title:  "Canvas",
		values: true,
		intro: "The canvas is passed to `paint`. When the size, the theme or `keyboard` changes, the program also receives\n" +
			"the signal `SIGWINCH`.",
		entries: []entry{
			both("Canvas.theme", "Canvas.Theme"), both("Canvas.width Canvas.height", "Canvas.Size"),
			both("Canvas.px_width Canvas.px_height", "Canvas.Pixels"), both("Canvas.keyboard", "Canvas.Keyboard"),
			both("Canvas.path", "Canvas.Path"), both("Canvas.closed"), both("", "Canvas.Context"),
			both("", "Canvas.File"), both("", "Canvas.Changed"),
		},
	},
	{
		entries: []entry{
			both("Canvas.ready", "Canvas.Ready"), both("Canvas.resize", "Canvas.Resize"),
			both("Canvas.pointer", "Canvas.Pointer"), both("Canvas.focus", "Canvas.Focus"),
			both("Canvas.raw", "Canvas.Raw"), both("Canvas.close", "Canvas.Close"),
		},
	},
}

// language is one page.
type language struct {
	file, intro string
	symbols     map[string]symbol
	golang      bool
}

const pyIntro = `# Python SDK

All functions and types of [` + "`pawbar.py`" + `](https://github.com/nekorg/pawbar/blob/main/sdk/python/pawbar.py).
[Writing a plugin](/docs/writing-a-plugin) explains them with examples.
`

const goIntro = `# Go SDK

All functions and types of [` + "`github.com/nekorg/pawbar/sdk/go`" + `](https://github.com/nekorg/pawbar/tree/main/sdk/go).
[Writing a plugin](/docs/writing-a-plugin) explains them with examples.
`

const pyTypesIntro = "The types are created with keyword arguments, or with positional arguments in the order of the table. An\n" +
	"optional field that isn't set is `None`."

const goTypesIntro = "An optional field that isn't set has the zero value, such as `\"\"`."

// in the order of the page, with what the schema can't know
var typeNotes = []struct{ name, py, golang string }{
	{"Render", "", ""},
	{"Item", "", ""},
	{"Icon", "", ""},
	{"Row", "", "`Submenu` is either `true` or a `[]pawbar.Row`."},
	{"Verb", "It also has the methods [`menu`](#verb-menu) and [`draw`](#verb-draw).", "It also has the methods [`Menu`](#verb-menu) and [`Draw`](#verb-draw)."},
	{"Hover", "", ""},
	{"Mouse", "", ""},
	{"Monitor", "", ""},
	{"Trigger", "It has the same fields as the arguments of [`bar.trigger`](#bar-trigger).", ""},
	{"Theme", "", ""},
	{"Colors", "", ""},
	{"Data", "The type is a `dict`, and a time can also be a `datetime`.", "The type is `map[string]any`, and a time can also be a `time.Time`."},
	{"Effects", "The type is a `dict`.", "The type is `map[string]pawbar.Data`."},
}

// symbol is a function or value of an SDK.
type symbol struct {
	sig string
	// params and ret are only kept for Python, where a decorator hides them
	params, ret string
	doc         []string // paragraphs
}

var receivers = map[string]string{"Bar": "bar", "Verb": "v", "Menu": "menu", "Canvas": "canvas", "Options": "options"}

func paragraphs(s string) []string {
	var out []string
	for _, p := range strings.Split(strings.TrimSpace(s), "\n\n") {
		if p = strings.Join(strings.Fields(p), " "); p != "" {
			out = append(out, p)
		}
	}
	return out
}

var (
	pyClass = regexp.MustCompile(`^class (\w+)`)
	pyDef   = regexp.MustCompile(`^    def ([a-z]\w*)\(self(?:, )?(.*?)\)(?: -> (.+))?:$`)
	pyAttr  = regexp.MustCompile(`^        self\.([a-z]\w*): (.+?) = `)
	goLink  = regexp.MustCompile(`\[(\w+(?:\.\w+)?)\]`)
)

// pySymbols reads the public part of pawbar.py, which has every signature on
// one line.
func pySymbols(t *testing.T) map[string]symbol {
	b, err := os.ReadFile("python/pawbar.py")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]symbol{}
	lines := strings.Split(string(b), "\n")
	docAt := func(i int) string {
		s, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), `"""`)
		for ok {
			if before, _, end := strings.Cut(s, `"""`); end {
				return before
			}
			i++
			s += "\n" + strings.TrimSpace(lines[i])
		}
		return ""
	}
	class, attr := "", ""
	for i, l := range lines {
		if m := pyClass.FindStringSubmatch(l); m != nil {
			class = m[1]
			if class == "_Opens" {
				class = "Verb"
			}
			if class == "Bar" {
				out["Bar"] = symbol{sig: "pawbar.Bar()", doc: paragraphs(docAt(i + 1))}
			}
			continue
		}
		recv, ok := receivers[class]
		if !ok {
			continue
		}
		if c, ok := strings.CutPrefix(l, "        #: "); ok {
			attr += " " + c
			continue
		}
		if m := pyAttr.FindStringSubmatch(l); m != nil && attr != "" {
			out[class+"."+m[1]] = symbol{sig: m[1], doc: paragraphs(attr)}
		} else if m := pyDef.FindStringSubmatch(l); m != nil {
			sig := recv + "." + m[1] + "(" + m[2] + ")"
			if len(sig)+len(m[3]) > 66 {
				sig = recv + "." + m[1] + "(\n    " + strings.Join(splitArgs(m[2]), ",\n    ") + ",\n)"
			}
			if m[3] != "" && m[3] != "None" {
				sig += " -> " + m[3]
			}
			out[class+"."+m[1]] = symbol{sig: sig, params: m[2], ret: m[3], doc: paragraphs(docAt(i + 1))}
		}
		attr = ""
	}
	return out
}

// splitArgs splits at the commas that aren't inside brackets.
func splitArgs(s string) []string {
	var out []string
	depth, from := 0, 0
	for i, r := range s {
		switch r {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[from:i]))
				from = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[from:]))
}

// decorated is how a function is registered in Python.
func (s symbol) decorated() (string, error) {
	const call = "Callable[["
	at, in := "", s.params
	if strings.HasPrefix(s.ret, call) {
		at, in = "("+s.params+")", strings.TrimPrefix(s.ret, call)
	}
	_, in, ok := strings.Cut(in, call)
	args, ret, ok2 := strings.Cut(in, "], ")
	if !ok || !ok2 {
		return "", fmt.Errorf("%s takes no function", s.sig)
	}
	depth := 0
	for i, r := range ret {
		if r == '[' {
			depth++
		} else if r == ']' {
			if depth--; depth < 0 {
				ret = ret[:i]
				break
			}
		}
	}
	if args != "" {
		name := map[string]string{"str": "id", "Verb": "v"}[args]
		if name == "" {
			name = strings.ToLower(args)
		}
		args = name + ": " + args
	}
	if ret != "None" {
		ret = " -> " + ret
	} else {
		ret = ""
	}
	name, _, _ := strings.Cut(s.sig, "(")
	return fmt.Sprintf("@%s%s\ndef fn(%s)%s: ...", name, at, args, ret), nil
}

func goSymbols(t *testing.T) map[string]symbol {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, "go", func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]symbol{}
	p := doc.New(pkgs["pawbar"], "github.com/nekorg/pawbar/sdk/go", 0)
	add := func(recv, prefix string, f *doc.Func) {
		sig := prefix + "." + f.Name + strings.TrimPrefix(types.ExprString(f.Decl.Type), "func")
		text := goLink.ReplaceAllString(f.Doc, "`$1`")
		out[recv+f.Name] = symbol{sig: sig, doc: paragraphs(text)}
	}
	for _, f := range p.Funcs {
		add("", "pawbar", f)
	}
	for _, typ := range p.Types {
		for _, f := range typ.Funcs {
			add("", "pawbar", f)
		}
		for _, f := range typ.Methods {
			if !ast.IsExported(f.Name) {
				continue
			}
			recv, ok := receivers[typ.Name]
			if !ok {
				t.Errorf("%s has methods, but no name in the reference", typ.Name)
			}
			add(typ.Name+".", recv, f)
		}
	}
	return out
}

func fold(s string) string {
	var b strings.Builder
	n := 0
	for i, w := range strings.Fields(s) {
		switch {
		case i == 0:
		case n+1+len(w) > 109:
			b.WriteByte('\n')
			n = 0
		default:
			b.WriteByte(' ')
			n++
		}
		b.WriteString(w)
		n += len(w)
	}
	return b.String()
}

var (
	goSets   = regexp.MustCompile(`^\w+ sets (?:the|a) function that is called`)
	goValue  = regexp.MustCompile(`^\w+ (?:returns|reports) (?:the value of |the )?`)
	pyWord   = regexp.MustCompile("`(?:id|data|name|path|png)`")
	typeWord = regexp.MustCompile("(^|[^\\[])`(\\w+)`")
	inCode   = regexp.MustCompile(`\w+`)
)

// plain drops what a Go comment starts with, the heading has the name.
func plain(s string) string {
	if t := goSets.ReplaceAllString(s, "Called"); t != s {
		return t
	}
	if _, rest, ok := strings.Cut(s, " "); ok {
		return strings.ToUpper(rest[:1]) + rest[1:]
	}
	return s
}

func isType(s string) bool {
	return slices.Contains(public, s) || s == "Bar" || s == "Menu" || s == "Canvas"
}

// linkTypes links types in backticks to their sections, except from there.
func linkTypes(s, self string) string {
	return typeWord.ReplaceAllStringFunc(s, func(m string) string {
		p := typeWord.FindStringSubmatch(m)
		if !isType(p[2]) || p[2] == self {
			return m
		}
		return p[1] + "[`" + p[2] + "`](#" + strings.ToLower(p[2]) + ")"
	})
}

// codeType is a type in backticks, linked if it has a section.
func codeType(s, self string) string {
	for _, w := range inCode.FindAllString(s, -1) {
		if isType(w) && w != self {
			return "[`" + s + "`](#" + strings.ToLower(w) + ")"
		}
	}
	return "`" + s + "`"
}

func (e entry) write(b *strings.Builder, sec section, l language) error {
	names := e.py
	if l.golang {
		names = e.golang
	}
	if len(names) == 0 {
		return nil
	}
	var sigs, text []string
	for i, n := range names {
		s := l.symbols[n]
		if len(s.doc) == 0 {
			return fmt.Errorf("%s has no comment", n)
		}
		switch {
		case sec.callbacks && !l.golang:
			sig, err := s.decorated()
			if err != nil {
				return err
			}
			sigs = append(sigs, sig)
		case sec.values && l.golang: // the receiver is in the title
			_, sig, _ := strings.Cut(s.sig, ".")
			sigs = append(sigs, sig)
		default:
			sigs = append(sigs, s.sig)
		}
		switch {
		case sec.values:
			if i == 0 {
				text = append(text, s.doc[0])
			}
		case !l.golang:
			text = append(text, s.doc...)
		case n == "New":
			text = append(text, "A plugin creates one bar, registers its functions, and then calls `Run`.")
		case i == 0:
			text = append(append(text, plain(s.doc[0])), s.doc[1:]...)
		default:
			name, rest, _ := strings.Cut(s.doc[0], " ")
			text = append(text, "`"+name+"` "+rest)
		}
	}
	if sec.values {
		if l.golang {
			text[0] = goValue.ReplaceAllString(text[0], "")
		}
		if len(names) > 1 {
			text[0] = map[string]string{
				"Canvas.width":    "size of the terminal in cells, with the padding",
				"Canvas.px_width": "size of the terminal in pixels",
			}[names[0]]
		}
		fmt.Fprintf(b, "| `%s` | %s |\n", strings.Join(sigs, "`, `"), linkTypes(strings.TrimSuffix(text[0], "."), ""))
		return nil
	}
	lang := map[bool]string{false: "python", true: "go"}[l.golang]
	if recv, fn, ok := strings.Cut(names[0], "."); ok {
		// the same anchors in both languages
		_, id, _ := strings.Cut(e.py[0], ".")
		fmt.Fprintf(b, "\n### `%s.%s` {#%s-%s}\n", receivers[recv], fn, strings.ToLower(recv), strings.ReplaceAll(id, "_", "-"))
	}
	fmt.Fprintf(b, "\n```%s\n%s\n```\n", lang, strings.Join(sigs, "\n"))
	for _, p := range text {
		fmt.Fprintf(b, "\n%s\n", fold(linkTypes(p, names[0])))
	}
	return nil
}

func (l language) writeTypes(b *strings.Builder, root *schema) error {
	intro := pyTypesIntro
	if l.golang {
		intro = goTypesIntro
	}
	b.WriteString("\n## Types\n\n" + intro + "\n")
	words := func(s string) string {
		if !l.golang {
			return s
		}
		return pyWord.ReplaceAllStringFunc(s, func(w string) string { return "`" + goName(strings.Trim(w, "`")) + "`" })
	}
	for _, n := range typeNotes {
		d := root.Defs.get(n.name)
		if d == nil {
			return fmt.Errorf("no type %s in the schema", n.name)
		}
		note := n.py
		if l.golang {
			note = n.golang
		}
		text := words("`" + n.name + "` " + d.Doc)
		fmt.Fprintf(b, "\n### `%s` {#%s}\n\n%s\n", n.name, strings.ToLower(n.name), fold(linkTypes(text+" "+note, n.name)))
		if d.Properties == nil {
			continue
		}
		b.WriteString("\n| Field | Type | Content |\n|---|---|---|\n")
		fields := d.pyFields()
		if l.golang {
			fields = d.fields()
		}
		for _, p := range fields {
			if p.Doc == "" {
				return fmt.Errorf("%s.%s has no description", n.name, p.name)
			}
			name, typ, content := p.name, pyType(p.schema), words(p.Doc)
			if name == "in" {
				name = "in_"
			}
			if l.golang {
				name, typ = goName(p.name), goType(root, p.schema)
				if p.Enum != nil {
					last := len(p.Enum) - 1
					content += ": `" + strings.Join(p.Enum[:last], "`, `") + "` or `" + p.Enum[last] + "`"
				}
			}
			typ = codeType(typ, n.name)
			if !slices.Contains(d.Required, p.name) {
				typ += ", optional"
			}
			fmt.Fprintf(b, "| `%s` | %s | %s |\n", name, typ, content)
		}
	}
	for _, n := range public {
		if !slices.ContainsFunc(typeNotes, func(t struct{ name, py, golang string }) bool { return t.name == n }) {
			return fmt.Errorf("the type %s is missing in the reference", n)
		}
	}
	return nil
}

// TestReference fails when the reference in the docs is stale or lacks
// something public. -update rewrites it.
func TestReference(t *testing.T) {
	root := protocol(t)
	for _, l := range []language{
		{"sdk-python.md", pyIntro, pySymbols(t), false},
		{"sdk-go.md", goIntro, goSymbols(t), true},
	} {
		var b strings.Builder
		b.WriteString("<!-- generated by go generate ./sdk, do not edit -->\n\n" + l.intro)
		used := map[string]bool{}
		for _, s := range reference {
			var part strings.Builder
			for _, e := range s.entries {
				for _, n := range append(slices.Clone(e.py), e.golang...) {
					used[n] = true
				}
				if err := e.write(&part, s, l); err != nil {
					t.Error(err)
				}
			}
			if part.Len() == 0 {
				continue // not in this language
			}
			if s.title != "" {
				b.WriteString("\n## " + s.title + "\n")
			}
			if s.intro != "" {
				intro := s.intro
				if l.golang {
					intro = strings.NewReplacer("`v.menu`", "`v.Menu`", "`keyboard`", "`Keyboard`").Replace(intro)
				}
				b.WriteString("\n" + intro + "\n")
			}
			if s.values {
				b.WriteString("\n| " + map[bool]string{false: "Attribute", true: "Method"}[l.golang] + " | Content |\n|---|---|\n")
			}
			b.WriteString(part.String())
		}
		for n := range l.symbols {
			if !used[n] {
				t.Errorf("%s is missing in the reference", n)
			}
		}
		if err := l.writeTypes(&b, root); err != nil {
			t.Error(err)
		}
		if t.Failed() {
			return
		}
		text := b.String()
		if !l.golang {
			text = strings.NewReplacer("`true`", "`True`", "`false`", "`False`").Replace(text)
		}
		file := docsDir + l.file
		if *update {
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		} else if got, _ := os.ReadFile(file); string(got) != text {
			t.Errorf("%s is stale, run go generate ./sdk", file)
		}
	}
}
