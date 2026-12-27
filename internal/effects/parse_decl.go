package effects

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
)

// SourceDecl is what an effect file declares, read without slangc. ok is
// false for the few files that need it.
func SourceDecl(src []byte) (Decl, bool) {
	d, err, ok := parseDeclFast(src)
	return d, ok && err == nil
}

// parseDeclFast lexes Params/State structs and user attributes straight from
// slang source, bypassing slangc -reflection-json. returns ok=false on
// preprocessor macros or unsupported syntax so caller falls back to slangc.
func parseDeclFast(src []byte) (d Decl, err error, ok bool) {
	if hasPreproc(src) {
		return Decl{}, nil, false
	}
	toks := lexSlang(string(src))
	var params, st *reflVar
	i := 0
	for i < len(toks) {
		var attrs []reflAttr
		for i < len(toks) && toks[i].text == "[" {
			a, next, aok := parseAttr(toks, i)
			if !aok {
				return Decl{}, nil, false
			}
			attrs = append(attrs, a)
			i = next
		}
		if i >= len(toks) {
			break
		}
		// skip modifiers before top-level struct
		for i < len(toks) && (toks[i].text == "public" || toks[i].text == "internal" || toks[i].text == "private") {
			i++
		}
		if i < len(toks) && toks[i].text == "struct" {
			if i+2 >= len(toks) || !toks[i+1].ident {
				return Decl{}, nil, false
			}
			name := toks[i+1].text
			if toks[i+2].text != "{" {
				// forward decl or inheritance; bail on Params/State
				if name == "Params" || name == "State" {
					return Decl{}, nil, false
				}
				i++
				continue
			}
			if name == "Params" || name == "State" {
				rv, next, sok := parseStructDef(toks, i+2, name, attrs)
				if !sok {
					return Decl{}, nil, false
				}
				if name == "Params" {
					params = rv
				} else {
					st = rv
				}
				i = next
				continue
			}
			// skip other structs
			i = skipBraces(toks, i+2)
			continue
		}
		if toks[i].text == "{" {
			i = skipBraces(toks, i)
			continue
		}
		i++
	}
	if params == nil {
		// let slangc report missing/malformed Params or catch preprocessor tricks
		return Decl{}, nil, false
	}
	hasState, update, pixelsFn, maskFn, usesRects := shape(src)
	if hasState && st == nil {
		return Decl{}, nil, false
	}
	d, err = parseDeclVars(params, st, update, pixelsFn, maskFn)
	if err != nil {
		return Decl{}, err, true
	}
	d.UsesRects = usesRects
	return d, nil, true
}

func hasPreproc(src []byte) bool {
	s := string(src)
	for line := range strings.SplitSeq(s, "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "#") {
			continue
		}
		// #language and #line are fine; anything else may alter Params/State
		if strings.HasPrefix(t, "#language") || strings.HasPrefix(t, "#line") {
			continue
		}
		return true
	}
	return false
}

type slangTok struct {
	text  string
	ident bool
	str   bool
	num   bool
}

func lexSlang(s string) []slangTok {
	var out []slangTok
	n := len(s)
	for i := 0; i < n; {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		// line comment
		if c == '/' && i+1 < n && s[i+1] == '/' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		// block comment
		if c == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			for i+1 < n && (s[i] != '*' || s[i+1] != '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		// preprocessor line (#language / #line)
		if c == '#' {
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		// string literal
		if c == '"' {
			j := i + 1
			for j < n && s[j] != '"' {
				if s[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				j++
			}
			if j < n {
				j++
			}
			out = append(out, slangTok{text: s[i:j], str: true})
			i = j
			continue
		}
		// identifier
		if c == '_' || unicode.IsLetter(rune(c)) {
			j := i + 1
			for j < n && (s[j] == '_' || unicode.IsLetter(rune(s[j])) || unicode.IsDigit(rune(s[j]))) {
				j++
			}
			out = append(out, slangTok{text: s[i:j], ident: true})
			i = j
			continue
		}
		// number (including leading dot or hex/exp/float suffix)
		if (c >= '0' && c <= '9') || (c == '.' && i+1 < n && s[i+1] >= '0' && s[i+1] <= '9') {
			j := i + 1
			for j < n {
				ch := s[j]
				if (ch == '+' || ch == '-') && j > i && (s[j-1] == 'e' || s[j-1] == 'E') {
					j++
					continue
				}
				if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '.' || ch == '_' {
					j++
					continue
				}
				break
			}
			out = append(out, slangTok{text: s[i:j], num: true})
			i = j
			continue
		}
		out = append(out, slangTok{text: s[i : i+1]})
		i++
	}
	return out
}

func skipBraces(toks []slangTok, i int) int {
	if i >= len(toks) || toks[i].text != "{" {
		return i
	}
	depth := 0
	for i < len(toks) {
		switch toks[i].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

func parseAttr(toks []slangTok, i int) (reflAttr, int, bool) {
	if i+2 >= len(toks) || toks[i].text != "[" || !toks[i+1].ident {
		return reflAttr{}, 0, false
	}
	a := reflAttr{Name: toks[i+1].text}
	i += 2
	if i < len(toks) && toks[i].text == "(" {
		i++
		for i < len(toks) && toks[i].text != ")" {
			raw, next, ok := parseAttrArg(toks, i)
			if !ok {
				return reflAttr{}, 0, false
			}
			a.Args = append(a.Args, raw)
			i = next
			if i < len(toks) && toks[i].text == "," {
				i++
			}
		}
		if i >= len(toks) || toks[i].text != ")" {
			return reflAttr{}, 0, false
		}
		i++
	}
	if i >= len(toks) || toks[i].text != "]" {
		return reflAttr{}, 0, false
	}
	return a, i + 1, true
}

func parseAttrArg(toks []slangTok, i int) (json.RawMessage, int, bool) {
	if i >= len(toks) {
		return nil, 0, false
	}
	t := toks[i]
	if t.str {
		// valid json string if unquoted via Go strconv.Unquote
		u, err := strconv.Unquote(t.text)
		if err != nil {
			return nil, 0, false
		}
		b, _ := json.Marshal(u)
		return b, i + 1, true
	}
	sign := ""
	if t.text == "-" || t.text == "+" {
		sign = t.text
		i++
		if i >= len(toks) {
			return nil, 0, false
		}
		t = toks[i]
	}
	if t.num {
		// strip slang numeric suffixes (f, F, u, U, l, L)
		s := strings.TrimRight(t.text, "fFuUlLhH")
		if sign == "-" {
			s = "-" + s
		}
		// try int first so int attributes (Margin, Trigger, Settle, Max, Target) unmarshal cleanly
		if !strings.ContainsAny(s, ".eE") {
			if iv, err := strconv.ParseInt(s, 0, 64); err == nil {
				b, _ := json.Marshal(iv)
				return b, i + 1, true
			}
		}
		fv, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, 0, false
		}
		b, _ := json.Marshal(fv)
		return b, i + 1, true
	}
	return nil, 0, false
}

func parseStructDef(toks []slangTok, i int, name string, attrs []reflAttr) (*reflVar, int, bool) {
	if i >= len(toks) || toks[i].text != "{" {
		return nil, 0, false
	}
	i++
	rv := &reflVar{
		Name: name,
		Type: reflType{
			Kind:        "struct",
			Name:        name,
			UserAttribs: attrs,
		},
	}
	for i < len(toks) && toks[i].text != "}" {
		var fattrs []reflAttr
		for i < len(toks) && toks[i].text == "[" {
			a, next, ok := parseAttr(toks, i)
			if !ok {
				return nil, 0, false
			}
			fattrs = append(fattrs, a)
			i = next
		}
		if i < len(toks) && toks[i].text == "}" {
			break
		}
		for i < len(toks) && (toks[i].text == "public" || toks[i].text == "internal" || toks[i].text == "private") {
			i++
		}
		ft, next, ok := parseSlangFieldType(toks, i)
		if !ok {
			return nil, 0, false
		}
		i = next
		// support comma-separated declarations: float a, b;
		for {
			if i >= len(toks) || !toks[i].ident {
				return nil, 0, false
			}
			fname := toks[i].text
			i++
			// bail on array brackets or initializers inside struct fields
			if i >= len(toks) || (toks[i].text != ";" && toks[i].text != ",") {
				return nil, 0, false
			}
			rv.Type.Fields = append(rv.Type.Fields, reflVar{
				Name:        fname,
				Type:        ft,
				UserAttribs: fattrs,
			})
			if toks[i].text == "," {
				i++
				continue
			}
			i++ // consume ';'
			break
		}
	}
	if i >= len(toks) || toks[i].text != "}" {
		return nil, 0, false
	}
	i++
	if i < len(toks) && toks[i].text == ";" {
		i++
	}
	return rv, i, true
}

func parseSlangFieldType(toks []slangTok, i int) (reflType, int, bool) {
	if i >= len(toks) || !toks[i].ident {
		return reflType{}, 0, false
	}
	name := toks[i].text
	if name == "Bulk" {
		return reflType{Kind: "struct", Name: "Bulk"}, i + 1, true
	}
	if name == "vector" && i+5 < len(toks) && toks[i+1].text == "<" && toks[i+3].text == "," && toks[i+5].text == ">" {
		sc, ok := scalarTypeName(toks[i+2].text)
		n, err := strconv.Atoi(toks[i+4].text)
		if !ok || err != nil || n < 2 || n > 4 {
			return reflType{}, 0, false
		}
		return reflType{
			Kind:        "vector",
			ElemCount:   n,
			ElementType: &reflType{Kind: "scalar", ScalarType: sc},
		}, i + 6, true
	}
	if sc, ok := scalarTypeName(name); ok {
		return reflType{Kind: "scalar", ScalarType: sc}, i + 1, true
	}
	if len(name) > 1 {
		last := name[len(name)-1]
		if last >= '2' && last <= '4' {
			if sc, ok := scalarTypeName(name[:len(name)-1]); ok {
				return reflType{
					Kind:        "vector",
					ElemCount:   int(last - '0'),
					ElementType: &reflType{Kind: "scalar", ScalarType: sc},
				}, i + 1, true
			}
		}
	}
	return reflType{}, 0, false
}

func scalarTypeName(s string) (string, bool) {
	switch s {
	case "float":
		return "float32", true
	case "int":
		return "int32", true
	case "uint":
		return "uint32", true
	case "bool":
		return "bool", true
	default:
		return "", false
	}
}
