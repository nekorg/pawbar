// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/goccy/go-yaml/ast"
	"github.com/itchyny/timefmt-go"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// P carries the placeholder values a module exposes to its format string,
// keyed by placeholder name.
type P map[string]any

// Part is one piece of rendered output. Shrink marks the piece elastic
// with that flex weight: when the bar runs out of room, elastic pieces give
// way — in proportion to their weights — before anything else is touched.
// Shrink 0 is rigid.
type Part struct {
	Text   string
	Shrink int
	// Elide is where the ellipsis goes when an elastic part is cut
	Elide Elide
	Style StyleDelta
}

// Elide is the end of an elastic run that gives way: the default cuts the
// tail, start keeps the tail, middle keeps both ends.
type Elide uint8

const (
	ElideEnd Elide = iota
	ElideStart
	ElideMiddle
)

var elideNames = []string{"end", "start", "middle"}

func (e Elide) String() string { return elideNames[e] }

func parseElide(s string) (Elide, error) {
	for i, n := range elideNames {
		if s == n {
			return Elide(i), nil
		}
	}
	return 0, fmt.Errorf("ellipsis position %q must be start, middle or end", s)
}

// Formatter renders placeholder data to the text shown in the bar.
//
// A formatter can offer several detail levels, widest first: when the bar
// runs short of room the layout steps down to a more compact level rather
// than truncating. Level 0 is what a module shows given the space.
type Formatter interface {
	Render(data P) (string, error)
	// Levels is how many detail levels this formatter offers; at least 1.
	Levels() int
	// RenderParts renders one level to pieces, so the layout can shrink
	// the elastic ones independently. The level is clamped to range. A
	// brace that fails shows ‹?› and its error is returned alongside the
	// parts, which are still usable.
	RenderParts(level int, data P) ([]Part, error)
}

// Format is a compiled format string.
//
// Syntax:
//
//	{name}          placeholder
//	{name:spec}     placeholder formatted with spec
//	{name~}         placeholder, elastic with weight 1
//	{name~2}        placeholder, elastic with weight 2
//	{name~2,middle} elastic, cut in the middle (start, middle or end)
//	{expr}          any expr-lang expression over the placeholders
//	[style] [/]     inline style tags
//	{{ }} [[ ]]     literal braces and brackets
//
// For time.Time values the spec is a strftime layout ({time:%H:%M}).
// For everything else the spec is a printf spec without the leading '%':
// a trailing letter is used as the verb ({load:.2f}), otherwise the verb
// is inferred ({vol:3} -> %3v). The two combine: {title~2,middle:.60s}.
// Specs and weights only go on plain names; inside expressions use
// fmt(v, spec), shrink(s, weight, position) and style(s, spec).
//
// A Format may hold several levels (compiled from a yaml list), widest
// first; the layout steps down them when space runs out.
type Format struct {
	srcs []string
	alts [][]ftok
}

type ftok struct {
	lit    string // literal text; used when name == "" and x == nil
	name   string
	spec   string
	shrink int // flex weight; 0 for rigid pieces and literals
	elide  Elide
	x      *expression
	style  StyleDelta
}

// failMark stands in for a brace that could not be rendered.
const failMark = "‹?›"

// CompileFormat parses a format string.
func CompileFormat(s string) (*Format, error) {
	toks, err := compileTokens(s)
	if err != nil {
		return nil, err
	}
	return &Format{srcs: []string{s}, alts: [][]ftok{toks}}, nil
}

// CompileFormatList parses a ladder of formats, widest first. The layout
// steps down the list when the bar runs short of room, so later entries
// should show strictly less than earlier ones.
func CompileFormatList(ss []string) (*Format, error) {
	if len(ss) == 0 {
		return nil, fmt.Errorf("format: a list of formats must not be empty")
	}
	f := &Format{srcs: slices.Clone(ss)}
	for _, s := range ss {
		toks, err := compileTokens(s)
		if err != nil {
			return nil, err
		}
		f.alts = append(f.alts, toks)
	}
	return f, nil
}

// braceEnd returns the index of the '}' closing the brace opened at
// s[open], skipping quoted strings and nested braces, or -1.
func braceEnd(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch c := s[i]; c {
		case '\'', '"', '`':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' && c != '`' {
					i++
				}
			}
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// plainBrace splits a brace body of the shortcut form
// name[~[w][,position]][:spec]. ok is false when the body is an expression.
func plainBrace(body string) (t ftok, ok bool, err error) {
	name, spec, _ := strings.Cut(body, ":")
	base, mark, marked := strings.Cut(name, "~")
	if !isIdent(base) {
		return ftok{}, false, nil
	}
	t = ftok{name: base, spec: spec}
	if !marked {
		return t, true, nil
	}
	t.shrink = 1
	weight, pos, hasPos := strings.Cut(mark, ",")
	if weight != "" {
		w, werr := strconv.Atoi(weight)
		if werr != nil || w <= 0 {
			if _, perr := parseElide(weight); perr == nil {
				return ftok{}, true, fmt.Errorf("the ellipsis position goes after a comma: {%s~,%s}", base, weight)
			}
			if strings.IndexFunc(weight, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' }) >= 0 {
				return ftok{}, true, fmt.Errorf("~ only goes on a plain name; wrap an expression in shrink() instead: {shrink(%s | ...)}", base)
			}
			return ftok{}, true, fmt.Errorf("shrink weight %q must be a positive integer", weight)
		}
		t.shrink = w
	}
	if hasPos {
		if t.elide, err = parseElide(pos); err != nil {
			return ftok{}, true, err
		}
	}
	return t, true, nil
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func compileTokens(s string) ([]ftok, error) {
	var toks []ftok
	var lit strings.Builder
	var stack []StyleDelta
	curStyle := func() StyleDelta {
		if len(stack) == 0 {
			return StyleDelta{}
		}
		return stack[len(stack)-1]
	}
	i := 0
	flushLit := func() {
		if lit.Len() > 0 {
			toks = append(toks, ftok{lit: lit.String(), style: curStyle()})
			lit.Reset()
		}
	}
	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], "{{"):
			lit.WriteByte('{')
			i += 2
		case strings.HasPrefix(s[i:], "}}"):
			lit.WriteByte('}')
			i += 2
		case strings.HasPrefix(s[i:], "[["):
			lit.WriteByte('[')
			i += 2
		case strings.HasPrefix(s[i:], "]]"):
			lit.WriteByte(']')
			i += 2
		case s[i] == ']':
			return nil, fmt.Errorf("format %q: unmatched ']' at column %d (use ']]' for a literal)", s, i+1)
		case s[i] == '[':
			body, rest, ok := strings.Cut(s[i+1:], "]")
			if !ok {
				return nil, fmt.Errorf("format %q: unclosed '[' at column %d (use '[[' for a literal)", s, i+1)
			}
			flushLit()
			trimmed := strings.TrimSpace(body)
			switch trimmed {
			case "/":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "/all":
				stack = stack[:0]
			default:
				delta, err := ParseStyleDelta(trimmed)
				if err != nil {
					return nil, fmt.Errorf("format %q: at column %d: %w", s, i+1, err)
				}
				stack = append(stack, delta.Over(curStyle()))
			}
			i = len(s) - len(rest)
		case s[i] == '}':
			return nil, fmt.Errorf("format %q: unmatched '}' at column %d (use '}}' for a literal)", s, i+1)
		case s[i] == '{':
			end := braceEnd(s, i)
			if end < 0 {
				return nil, fmt.Errorf("format %q: unclosed '{' at column %d (use '{{' for a literal)", s, i+1)
			}
			tok, err := compileBrace(s[i+1 : end])
			if err != nil {
				return nil, fmt.Errorf("format %q: at column %d: %w", s, i+1, err)
			}
			flushLit()
			tok.style = curStyle()
			toks = append(toks, tok)
			i = end + 1
		default:
			lit.WriteByte(s[i])
			i++
		}
	}
	flushLit()
	return toks, nil
}

func compileBrace(body string) (ftok, error) {
	tok, plain, err := plainBrace(body)
	if err != nil {
		return ftok{}, err
	}
	if plain {
		return tok, nil
	}
	src := strings.TrimSpace(body)
	switch {
	case src == "":
		return ftok{}, fmt.Errorf("empty placeholder")
	case src[0] == '{':
		return ftok{}, fmt.Errorf("an expression cannot start with '{', wrap it in parentheses")
	}
	x, err := compileExpr(src)
	if err != nil {
		return ftok{}, err
	}
	return ftok{x: x}, nil
}

// MustFormat compiles a placeholder format and panics on failure. Intended
// for Def defaults built from constants.
func MustFormat(s string) *Format {
	f, err := CompileFormat(s)
	if err != nil {
		panic(err)
	}
	return f
}

// UnmarshalYAML accepts a single format, or a list of them widest first:
//
//	format: "{icon} {percent}%"
//	format: ["{icon} {percent}% ({time})", "{icon} {percent}%", "{icon}"]
func (f *Format) UnmarshalYAML(n ast.Node) error {
	if yamlx.IsSeq(n) {
		var ss []string
		if err := yamlx.Decode(n, &ss); err != nil {
			return err
		}
		c, err := CompileFormatList(ss)
		if err != nil {
			return err
		}
		*f = *c
		return nil
	}
	var s string
	if err := yamlx.Decode(n, &s); err != nil {
		return err
	}
	c, err := CompileFormat(s)
	if err != nil {
		return err
	}
	*f = *c
	return nil
}

// String returns the source text the format was compiled from; a ladder
// renders as its levels in order.
func (f *Format) String() string {
	if len(f.srcs) == 1 {
		return f.srcs[0]
	}
	return "[" + strings.Join(f.srcs, ", ") + "]"
}

func (f *Format) MarshalYAML() (any, error) {
	if len(f.srcs) == 1 {
		return f.srcs[0], nil
	}
	return f.srcs, nil
}

// Levels is how many detail levels the format offers.
func (f *Format) Levels() int { return len(f.alts) }

// Placeholders returns the distinct placeholder names referenced, across
// every level.
func (f *Format) Placeholders() []string {
	seen := make(map[string]bool)
	var out []string
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, toks := range f.alts {
		for _, t := range toks {
			switch {
			case t.name != "":
				add(t.name)
			case t.x != nil:
				for _, v := range t.x.vars {
					add(v)
				}
			}
		}
	}
	return out
}

// BadColors lists the colors in style tags that mean nothing with vars,
// like an @name nobody defines.
func (f *Format) BadColors(vars map[string]string) []string {
	var out []string
	for _, toks := range f.alts {
		for _, t := range toks {
			for _, c := range []string{t.style.Fg, t.style.Bg} {
				if c == "" || slices.Contains(out, c) {
					continue
				}
				if _, ok := resolveStyleColor(c, vars); !ok {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

// Refs lists the literal keys read off root across every level, the
// tables in maps.icons[name] for root "maps".
func (f *Format) Refs(root string) []string {
	var out []string
	for _, toks := range f.alts {
		for _, t := range toks {
			if t.x == nil {
				continue
			}
			for _, k := range t.x.refs[root] {
				if !slices.Contains(out, k) {
					out = append(out, k)
				}
			}
		}
	}
	return out
}

func (f *Format) Render(data P) (string, error) {
	parts, err := f.RenderParts(0, data)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String(), err
}

// RenderParts renders each elastic piece as its own part; everything
// between them coalesces into rigid parts.
func (f *Format) RenderParts(level int, data P) ([]Part, error) {
	level = min(max(level, 0), len(f.alts)-1)

	var out []Part
	var errs []error
	var lit strings.Builder
	var litStyle StyleDelta
	flush := func() {
		if lit.Len() > 0 {
			out = append(out, Part{Text: lit.String(), Style: litStyle})
			lit.Reset()
		}
	}
	writeRigid := func(s string, st StyleDelta) {
		if s == "" {
			return
		}
		if lit.Len() > 0 && st != litStyle {
			flush()
		}
		if lit.Len() == 0 {
			litStyle = st
		}
		lit.WriteString(s)
	}
	write := func(p Part) {
		if p.Shrink == 0 {
			writeRigid(p.Text, p.Style)
			return
		}
		flush()
		out = append(out, p)
	}
	for _, t := range f.alts[level] {
		switch {
		case t.x != nil:
			v, err := t.x.eval(data)
			if err != nil {
				errs = append(errs, err)
				writeRigid(failMark, t.style)
				continue
			}
			for _, p := range splitMarks(valueText(v)) {
				p.Style = p.Style.Over(t.style)
				write(p)
			}
		case t.name != "":
			v, ok := data[t.name]
			if !ok {
				errs = append(errs, fmt.Errorf("{%s}: no value for placeholder %q", t.name, t.name))
				writeRigid(failMark, t.style)
				continue
			}
			s, err := formatValue(v, t.spec)
			if err != nil {
				errs = append(errs, fmt.Errorf("{%s:%s}: %w", t.name, t.spec, err))
				writeRigid(failMark, t.style)
				continue
			}
			write(Part{Text: s, Shrink: t.shrink, Elide: t.elide, Style: t.style})
		default:
			writeRigid(t.lit, t.style)
		}
	}
	flush()
	return out, errors.Join(errs...)
}

func formatValue(v any, spec string) (string, error) {
	if t, ok := v.(time.Time); ok {
		if spec == "" {
			spec = "%H:%M"
		}
		return timefmt.Format(t, spec), nil
	}
	if spec == "" {
		return valueText(v), nil
	}
	switch v.(type) {
	case nil, string, bool:
		if !specFits(v, spec) {
			return valueText(v), nil
		}
	}
	last := spec[len(spec)-1]
	if _, text := v.(string); !text && strings.IndexByte("eEfFgG", last) >= 0 {
		// go refuses decimals on whole numbers
		if n, ok := toFloat(v); ok {
			v = n
		}
	}
	if last >= 'a' && last <= 'z' || last >= 'A' && last <= 'Z' {
		return fmt.Sprintf("%"+spec, v), nil
	}
	return fmt.Sprintf("%"+spec+"v", v), nil
}

// specFits tries a printf spec on v, go marks a misfit with %!
func specFits(v any, spec string) bool {
	if _, text := v.(string); text {
		v = ""
	}
	if last := spec[len(spec)-1]; last < 'A' || last > 'z' || last > 'Z' && last < 'a' {
		spec += "v"
	}
	return !strings.Contains(fmt.Sprintf("%"+spec, v), "%!")
}

type specUse struct{ name, spec string }

// BadSpecs lists the placeholders with a format their kind can't take, like
// decimals on text.
func (f *Format) BadSpecs(phs []Placeholder) []string {
	samples := map[string]any{}
	for _, p := range phs {
		switch p.Kind {
		case KindString:
			samples[p.Name] = ""
		case KindBool:
			samples[p.Name] = true
		}
	}
	var out []string
	check := func(u specUse) {
		v, ok := samples[u.name]
		if s := u.name + ":" + u.spec; ok && u.spec != "" && !specFits(v, u.spec) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, toks := range f.alts {
		for _, t := range toks {
			if t.x == nil {
				check(specUse{t.name, t.spec})
				continue
			}
			for _, u := range t.x.specs {
				check(u)
			}
		}
	}
	return out
}

// TimeGranularity inspects every strftime spec in the format and returns
// the smallest time unit it displays, or 0 if no time directives appear.
// Modules use it to derive an automatic tick interval from the format.
//
// It folds across every level, so the tick stays fast enough for whichever
// level the layout ends up showing.
func (f *Format) TimeGranularity() time.Duration {
	g := time.Duration(0)
	fold := func(spec string) {
		if d := StrftimeGranularity(spec); d > 0 && (g == 0 || d < g) {
			g = d
		}
	}
	for _, toks := range f.alts {
		for _, t := range toks {
			switch {
			case t.x != nil:
				for _, spec := range t.x.timeSpecs {
					fold(spec)
				}
			case t.name != "" && strings.Contains(t.spec, "%"):
				fold(t.spec)
			}
		}
	}
	return g
}

// StrftimeGranularity returns the smallest time unit a strftime layout
// displays, or 0 if it contains no known directives.
func StrftimeGranularity(layout string) time.Duration {
	containsAny := func(needles ...string) bool {
		for _, n := range needles {
			if strings.Contains(layout, n) {
				return true
			}
		}
		return false
	}
	switch {
	case containsAny("%L", "%N", "%f"):
		return time.Millisecond
	case containsAny("%S", "%s", "%T", "%X", "%c"):
		return time.Second
	case containsAny("%M", "%R"):
		return time.Minute
	case containsAny("%H", "%I", "%k", "%l", "%p", "%P"):
		return time.Hour
	case containsAny("%d", "%e", "%j", "%a", "%A", "%u", "%w",
		"%m", "%b", "%B", "%y", "%Y", "%D", "%F", "%x"):
		return 24 * time.Hour
	default:
		return 0
	}
}

// in-band markers the shrink and style functions wrap their text in:
//
//	\x00\x02<weight>,<elide>\x01 ... \x00\x03
//	\x00\x04<hex of spec>\x01   ... \x00\x05
//
// no letters outside the hex, so upper() and lower() can't break them
const (
	markOpen      = "\x00"
	markEnd       = "\x01"
	markShrink    = markOpen + "\x02"
	markShrinkEnd = markOpen + "\x03"
	markStyle     = markOpen + "\x04"
	markStyleEnd  = markOpen + "\x05"
)

// splitMarks recovers the parts marked by shrink and style. stray or
// mangled markers are dropped so control bytes never leak.
func splitMarks(s string) []Part {
	if !strings.Contains(s, markOpen) {
		if s == "" {
			return nil
		}
		return []Part{{Text: s}}
	}

	var out []Part
	var lit strings.Builder
	type elastic struct {
		w int
		e Elide
	}
	var shrinkStack []elastic
	var styleStack []StyleDelta

	curShrink := func() elastic {
		if len(shrinkStack) == 0 {
			return elastic{}
		}
		return shrinkStack[len(shrinkStack)-1]
	}
	curStyle := func() StyleDelta {
		if len(styleStack) == 0 {
			return StyleDelta{}
		}
		return styleStack[len(styleStack)-1]
	}
	flush := func() {
		if lit.Len() > 0 {
			el := curShrink()
			out = append(out, Part{Text: lit.String(), Shrink: el.w, Elide: el.e, Style: curStyle()})
			lit.Reset()
		}
	}

	bad := false
	for i := 0; i < len(s); {
		if s[i] == markEnd[0] {
			bad = true
			i++
			continue
		}
		if s[i] != markOpen[0] {
			lit.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			bad = true
			i++
			continue
		}
		switch s[i+1] {
		case markShrink[1]:
			end := strings.IndexByte(s[i+2:], markEnd[0])
			if end < 0 {
				bad = true
				i += 2
				continue
			}
			ws, es, _ := strings.Cut(s[i+2:i+2+end], ",")
			w, err := strconv.Atoi(ws)
			e, eerr := strconv.Atoi(es)
			if err != nil || w <= 0 || eerr != nil || e < 0 || e >= len(elideNames) {
				bad = true
				i += 2
				continue
			}
			flush()
			shrinkStack = append(shrinkStack, elastic{w, Elide(e)})
			i = i + 2 + end + 1
		case markShrinkEnd[1]:
			if len(shrinkStack) == 0 {
				bad = true
			} else {
				flush()
				shrinkStack = shrinkStack[:len(shrinkStack)-1]
			}
			i += 2
		case markStyle[1]:
			end := strings.IndexByte(s[i+2:], markEnd[0])
			if end < 0 {
				bad = true
				i += 2
				continue
			}
			spec, herr := hex.DecodeString(s[i+2 : i+2+end])
			delta, err := ParseStyleDelta(string(spec))
			if herr != nil || err != nil {
				bad = true
				i += 2
				continue
			}
			flush()
			styleStack = append(styleStack, delta.Over(curStyle()))
			i = i + 2 + end + 1
		case markStyleEnd[1]:
			if len(styleStack) == 0 {
				bad = true
			} else {
				flush()
				styleStack = styleStack[:len(styleStack)-1]
			}
			i += 2
		default:
			bad = true
			i += 2
		}
	}
	flush()
	if bad || len(shrinkStack) > 0 || len(styleStack) > 0 {
		// something rewrote the marks; keep the text, drop the structure
		var b strings.Builder
		for _, p := range out {
			b.WriteString(p.Text)
		}
		if b.Len() == 0 {
			return nil
		}
		return []Part{{Text: b.String()}}
	}
	return out
}
