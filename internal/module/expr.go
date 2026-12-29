// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
)

// expression is one compiled brace expression.
type expression struct {
	src  string
	prog *vm.Program
	// vars are the placeholders it reads; a missing one fails the brace
	// instead of evaluating to nil
	vars []string
	// timeSpecs are the strftime layouts passed to fmt, for tick
	// granularity
	timeSpecs []string
	// specs are the literal formats passed to fmt with a placeholder
	specs []specUse
	// refs are literal keys read off a variable: maps.icons, states.muted
	refs map[string][]string
}

var builtinNames = func() map[string]bool {
	m := make(map[string]bool, len(builtin.Builtins))
	for _, f := range builtin.Builtins {
		m[f.Name] = true
	}
	return m
}()

// pawbar's own functions; registered on every expression
var exprFuncs = []expr.Option{
	expr.Function("fmt", func(args ...any) (any, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("fmt: want (value, spec), got %d arguments", len(args))
		}
		spec, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("fmt: spec must be a string, got %T", args[1])
		}
		return formatValue(args[0], spec)
	}),
	expr.Function("shrink", func(args ...any) (any, error) {
		weight := 1
		elide := ElideEnd
		if len(args) < 1 || len(args) > 3 {
			return nil, fmt.Errorf("shrink: want (value), (value, weight) or (value, weight, position), got %d arguments", len(args))
		}
		if len(args) >= 2 {
			w, ok := toInt(args[1])
			if !ok || w <= 0 {
				return nil, fmt.Errorf("shrink: weight must be a positive integer, got %v", args[1])
			}
			weight = w
		}
		if len(args) == 3 {
			pos, ok := args[2].(string)
			if !ok {
				return nil, fmt.Errorf("shrink: position must be a string, got %T", args[2])
			}
			e, err := parseElide(pos)
			if err != nil {
				return nil, fmt.Errorf("shrink: %w", err)
			}
			elide = e
		}
		return markShrink + strconv.Itoa(weight) + "," + strconv.Itoa(int(elide)) + markEnd + valueText(args[0]) + markShrinkEnd, nil
	}),
	expr.Function("style", func(args ...any) (any, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("style: want (value, spec), got %d arguments", len(args))
		}
		spec, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("style: spec must be a string, got %T", args[1])
		}
		if _, err := ParseStyleDelta(spec); err != nil {
			return nil, fmt.Errorf("style: %w", err)
		}
		return markStyle + hex.EncodeToString([]byte(spec)) + markEnd + valueText(args[0]) + markStyleEnd, nil
	}),
	expr.Function("sub", func(args ...any) (any, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("sub: want (value, regex, replacement), got %d arguments", len(args))
		}
		pat, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("sub: regex must be a string, got %T", args[1])
		}
		repl, ok := args[2].(string)
		if !ok {
			return nil, fmt.Errorf("sub: replacement must be a string, got %T", args[2])
		}
		re, err := cachedRegexp(pat)
		if err != nil {
			return nil, fmt.Errorf("sub: %w", err)
		}
		return re.ReplaceAllString(valueText(args[0]), repl), nil
	}),
	expr.Function("clamp", func(args ...any) (any, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("clamp: want (value, lo, hi), got %d arguments", len(args))
		}
		var f [3]float64
		for i, a := range args {
			v, ok := toFloat(a)
			if !ok {
				return nil, fmt.Errorf("clamp: not a number: %v", a)
			}
			f[i] = v
		}
		return min(max(f[0], f[1]), f[2]), nil
	}),
}

var exprFuncNames = map[string]bool{"fmt": true, "shrink": true, "style": true, "clamp": true, "sub": true}

// regexes compiled by sub, keyed by pattern. a title changes every few
// seconds and recompiling each time is waste
var regexCache sync.Map

func cachedRegexp(pat string) (*regexp.Regexp, error) {
	if re, ok := regexCache.Load(pat); ok {
		return re.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, fmt.Errorf("bad regex %q: %s", pat, strings.TrimPrefix(err.Error(), "error parsing regexp: "))
	}
	regexCache.Store(pat, re)
	return re, nil
}

// compileExpr compiles an expression. A bare identifier always means the
// placeholder, even when a builtin shares its name (backlight's max).
func compileExpr(src string) (*expression, error) {
	tree, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s", firstLine(err.Error()))
	}
	scan := newIdentScan()
	ast.Walk(&tree.Node, scan)
	opts := append([]expr.Option{}, exprFuncs...)
	e := &expression{src: src}
	for _, name := range scan.order {
		if scan.called[name] && !builtinNames[name] && !exprFuncNames[name] && !scan.bound[name] {
			return nil, fmt.Errorf("unknown function %q", name)
		}
		if scan.called[name] || scan.bound[name] || exprFuncNames[name] {
			continue
		}
		if builtinNames[name] {
			opts = append(opts, expr.DisableBuiltin(name))
		}
		e.vars = append(e.vars, name)
	}
	for _, pat := range scan.regexes {
		if _, err := cachedRegexp(pat); err != nil {
			return nil, fmt.Errorf("sub: %w", err)
		}
	}
	e.timeSpecs = scan.timeSpecs
	e.specs = scan.specs
	e.refs = scan.refs
	prog, err := expr.Compile(src, opts...)
	if err != nil {
		return nil, fmt.Errorf("%s", firstLine(err.Error()))
	}
	e.prog = prog
	return e, nil
}

func (e *expression) eval(data P) (any, error) {
	for _, v := range e.vars {
		if _, ok := data[v]; !ok {
			return nil, fmt.Errorf("{%s}: no value for placeholder %q", e.src, v)
		}
	}
	out, err := e.run(data)
	if err != nil {
		return nil, fmt.Errorf("{%s}: %s", e.src, firstLine(err.Error()))
	}
	return out, nil
}

func (e *expression) run(env map[string]any) (any, error) {
	return expr.Run(e.prog, env)
}

// identScan sorts an expression's identifiers into variables, callees and
// let bindings.
type identScan struct {
	order     []string
	seen      map[string]bool
	called    map[string]bool
	bound     map[string]bool
	timeSpecs []string
	specs     []specUse
	// literal sub() patterns, checked at compile time
	regexes []string
	refs    map[string][]string
}

func newIdentScan() *identScan {
	return &identScan{seen: map[string]bool{}, called: map[string]bool{}, bound: map[string]bool{}}
}

func (s *identScan) Visit(n *ast.Node) {
	switch v := (*n).(type) {
	case *ast.IdentifierNode:
		if !s.seen[v.Value] {
			s.seen[v.Value] = true
			s.order = append(s.order, v.Value)
		}
	case *ast.CallNode:
		if id, ok := v.Callee.(*ast.IdentifierNode); ok {
			s.called[id.Value] = true
			if id.Value == "fmt" && len(v.Arguments) == 2 {
				if lit, ok := v.Arguments[1].(*ast.StringNode); ok {
					if strings.Contains(lit.Value, "%") {
						s.timeSpecs = append(s.timeSpecs, lit.Value)
					}
					if arg, ok := v.Arguments[0].(*ast.IdentifierNode); ok {
						s.specs = append(s.specs, specUse{arg.Value, lit.Value})
					}
				}
			}
			if id.Value == "sub" && len(v.Arguments) == 3 {
				if lit, ok := v.Arguments[1].(*ast.StringNode); ok {
					s.regexes = append(s.regexes, lit.Value)
				}
			}
		}
	case *ast.MemberNode:
		root, ok := v.Node.(*ast.IdentifierNode)
		key, lit := v.Property.(*ast.StringNode)
		if ok && lit && !slices.Contains(s.refs[root.Value], key.Value) {
			if s.refs == nil {
				s.refs = map[string][]string{}
			}
			s.refs[root.Value] = append(s.refs[root.Value], key.Value)
		}
	case *ast.VariableDeclaratorNode:
		s.bound[v.Name] = true
	}
}

// valueText is how a brace shows a value.
func valueText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case time.Time:
		return t.Format("15:04")
	}
	return fmt.Sprint(v)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// toInt coerces a number to an int, accepting floats that are whole.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), n == math.Trunc(n)
	default:
		return 0, false
	}
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
