// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/yamlx"
)

var effectColorRe = regexp.MustCompile(`^(@[a-z][a-z0-9_-]*|#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?)$`)

// EffectVal is one shader parameter value decoded from YAML: a number, bool,
// 1 to 4 element number vector, colour string ("#rrggbb[aa]" / "@name"), or a
// string holding exactly one brace expression ("{vol / 100}") evaluated
// against module placeholder data.
type EffectVal struct {
	Nums  []float64
	Color string
	Expr  string
	x     *expression
}

// IsDynamic reports whether v is an expression evaluated per render.
func (v EffectVal) IsDynamic() bool { return v.x != nil }

// Equal reports whether a and b hold the same parameter value.
func (a EffectVal) Equal(b EffectVal) bool {
	return a.Color == b.Color && a.Expr == b.Expr && slices.Equal(a.Nums, b.Nums)
}

func (v EffectVal) clone() EffectVal {
	return EffectVal{Nums: slices.Clone(v.Nums), Color: v.Color, Expr: v.Expr, x: v.x}
}

// IsStateParam reports whether param names a writable State field on p.
func IsStateParam(p effects.Params, param string) bool {
	d := p.Decl()
	if d == nil {
		return false
	}
	f, ok := d.Field(param)
	return ok && (f.Mode == effects.SetOnce || f.Mode == effects.Target)
}

// Apply writes static value v into param (or writable State field) on p.
func (v EffectVal) Apply(p effects.Params, param string) error {
	return v.ApplyWithData(p, param, nil)
}

// ApplyWithData evaluates v (running its expression when dynamic) and writes
// the result into param or writable State field on p.
func (v EffectVal) ApplyWithData(p effects.Params, param string, data P) error {
	val := v
	if v.x != nil {
		var err error
		val, err = v.eval(data)
		if err != nil {
			return err
		}
	}
	if val.Color != "" {
		if strings.HasPrefix(val.Color, "@") {
			return p.SetTheme(param, val.Color)
		}
		return p.SetColorHex(param, val.Color)
	}
	if IsStateParam(p, param) {
		return p.SetStateIfChanged(param, val.Nums...)
	}
	return p.Set(param, val.Nums...)
}

func (v EffectVal) eval(data P) (EffectVal, error) {
	out, err := v.x.eval(data)
	if err != nil {
		return EffectVal{}, err
	}
	val, err := effectValOf(out)
	if err != nil {
		return EffectVal{}, fmt.Errorf("%s: %w", v.Expr, err)
	}
	return val, nil
}

// effectValOf converts an expression result: numbers and bools are scalars,
// lists of them are vectors, strings are colours.
func effectValOf(out any) (EffectVal, error) {
	num := func(e any) (float64, bool) {
		if b, ok := e.(bool); ok {
			if b {
				return 1, true
			}
			return 0, true
		}
		if _, ok := e.(string); ok {
			return 0, false
		}
		return toFloat(e)
	}
	switch t := out.(type) {
	case string:
		if !effectColorRe.MatchString(t) {
			return EffectVal{}, fmt.Errorf("string result %q is not a colour (#rrggbb / @name)", t)
		}
		return EffectVal{Color: t}, nil
	case []any:
		if len(t) < 1 || len(t) > 4 {
			return EffectVal{}, fmt.Errorf("vector must have 1 to 4 elements, got %d", len(t))
		}
		nums := make([]float64, len(t))
		for i, e := range t {
			f, ok := num(e)
			if !ok {
				return EffectVal{}, fmt.Errorf("vector element %d: expected number or bool, got %T", i, e)
			}
			nums[i] = f
		}
		return EffectVal{Nums: nums}, nil
	}
	f, ok := num(out)
	if !ok {
		return EffectVal{}, fmt.Errorf("expected number, bool, 1-4 vector, or colour, got %T", out)
	}
	return EffectVal{Nums: []float64{f}}, nil
}

// compileEffectExpr compiles a param string that is exactly one brace.
func compileEffectExpr(s string) (*expression, error) {
	if braceEnd(s, 0) != len(s)-1 {
		return nil, fmt.Errorf("a dynamic value must be exactly one {expression}")
	}
	body := strings.TrimSpace(s[1 : len(s)-1])
	switch {
	case body == "":
		return nil, fmt.Errorf("empty expression")
	case body[0] == '{':
		return nil, fmt.Errorf("an expression cannot start with '{', wrap it in parentheses")
	}
	return compileExpr(body)
}

// UnmarshalYAML decodes a scalar number, bool, colour string, "{expression}"
// string, or numeric sequence (length 1 to 4).
func (v *EffectVal) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsBool(n) {
			if yamlx.Text(n) == "true" {
				v.Nums = []float64{1}
			} else {
				v.Nums = []float64{0}
			}
			return nil
		}
		if yamlx.IsNumber(n) {
			f, err := strconv.ParseFloat(yamlx.Text(n), 64)
			if err != nil {
				return fmt.Errorf("invalid number %q", yamlx.Text(n))
			}
			v.Nums = []float64{f}
			return nil
		}
		if yamlx.IsString(n) {
			if effectColorRe.MatchString(yamlx.Text(n)) {
				v.Color = yamlx.Text(n)
				return nil
			}
			if strings.HasPrefix(yamlx.Text(n), "{") {
				x, err := compileEffectExpr(yamlx.Text(n))
				if err != nil {
					return fmt.Errorf("invalid expression %q: %w", yamlx.Text(n), err)
				}
				v.Expr = yamlx.Text(n)
				v.x = x
				return nil
			}
		}
		return fmt.Errorf("expected number, bool, vector, colour (#rrggbb / @name), or \"{expression}\", got %q", yamlx.Text(n))
	case yamlx.Seq:
		if yamlx.Len(n) < 1 || yamlx.Len(n) > 4 {
			return fmt.Errorf("vector must have 1 to 4 elements, got %d", yamlx.Len(n))
		}
		nums := make([]float64, yamlx.Len(n))
		for i, el := range yamlx.Items(n) {
			if !yamlx.IsScalar(el) {
				return fmt.Errorf("vector element %d must be a number or bool", i)
			}
			switch {
			case yamlx.IsBool(el):
				if yamlx.Text(el) == "true" {
					nums[i] = 1
				}
			case yamlx.IsNumber(el):
				f, err := strconv.ParseFloat(yamlx.Text(el), 64)
				if err != nil {
					return fmt.Errorf("vector element %d: invalid number %q", i, yamlx.Text(el))
				}
				nums[i] = f
			default:
				return fmt.Errorf("vector element %d: expected number or bool, got %q", i, yamlx.Text(el))
			}
		}
		v.Nums = nums
		return nil
	default:
		return fmt.Errorf("expected number, bool, vector, or colour")
	}
}

// EffectSpec configures one named shader effect in a Block.
type EffectSpec struct {
	Off    bool
	Params map[string]EffectVal
}

// Equal reports whether two EffectSpecs are identical.
func (s EffectSpec) Equal(o EffectSpec) bool {
	if s.Off != o.Off || len(s.Params) != len(o.Params) {
		return false
	}
	for k, v := range s.Params {
		ov, ok := o.Params[k]
		if !ok || !v.Equal(ov) {
			return false
		}
	}
	return true
}

// Clone returns an independent copy of s.
func (s EffectSpec) Clone() EffectSpec {
	out := EffectSpec{Off: s.Off}
	if len(s.Params) > 0 {
		out.Params = make(map[string]EffectVal, len(s.Params))
		for k, v := range s.Params {
			out.Params[k] = v.clone()
		}
	}
	return out
}

func sameEffectSpec(a, b *EffectSpec) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// Effects is the `effects:` field on Block. A nil *Effects inherits everything;
// Clear drops all inherited and module-attached effects before layering Items.
type Effects struct {
	Clear bool
	Order []string
	Items map[string]EffectSpec
}

// Clone returns an independent copy of e.
func (e *Effects) Clone() *Effects {
	if e == nil {
		return nil
	}
	out := &Effects{Clear: e.Clear, Order: slices.Clone(e.Order)}
	if len(e.Items) > 0 {
		out.Items = make(map[string]EffectSpec, len(e.Items))
		for k, v := range e.Items {
			out.Items[k] = v.Clone()
		}
	}
	return out
}

// Over layers e on top of base, merging per effect and per parameter.
func (e *Effects) Over(base *Effects) *Effects {
	if e == nil {
		return base
	}
	if e.Clear || base == nil {
		return e.Clone()
	}
	out := base.Clone()
	if out.Items == nil && len(e.Items) > 0 {
		out.Items = make(map[string]EffectSpec, len(e.Items))
	}
	for _, name := range e.Order {
		spec := e.Items[name]
		if !slices.Contains(out.Order, name) {
			out.Order = append(out.Order, name)
		}
		if spec.Off {
			out.Items[name] = EffectSpec{Off: true}
			continue
		}
		prev, ok := out.Items[name]
		if ok && !prev.Off {
			merged := prev.Clone()
			if len(spec.Params) > 0 {
				if merged.Params == nil {
					merged.Params = make(map[string]EffectVal, len(spec.Params))
				}
				for k, v := range spec.Params {
					merged.Params[k] = v.clone()
				}
			}
			out.Items[name] = merged
		} else {
			out.Items[name] = spec.Clone()
		}
	}
	return out
}

// GlowSpec returns the resolved hover-glow override from e, or nil for the
// default hover glow.
func (e *Effects) GlowSpec() *EffectSpec {
	if e == nil {
		return nil
	}
	if spec, ok := e.Items["glow"]; ok {
		c := spec.Clone()
		return &c
	}
	if e.Clear {
		return &EffectSpec{Off: true}
	}
	return nil
}

// UnmarshalYAML decodes `effects:` from a string shorthand (`fade`, `none`),
// bool (`false`), null (`~`), or a mapping of effect names to bool/null/params.
func (e *Effects) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) || (yamlx.IsBool(n) && yamlx.Text(n) == "false") || (yamlx.IsString(n) && (yamlx.Text(n) == "none" || yamlx.Text(n) == "")) {
			e.Clear = true
			return nil
		}
		if !yamlx.IsString(n) {
			return fmt.Errorf("effects must be an effect name, none, false, or a mapping")
		}
		if !effects.ValidName(yamlx.Text(n)) {
			return fmt.Errorf("invalid effect name %q", yamlx.Text(n))
		}
		e.Order = []string{yamlx.Text(n)}
		e.Items = map[string]EffectSpec{yamlx.Text(n): {}}
		return nil
	case yamlx.Map:
		e.Items = make(map[string]EffectSpec, yamlx.Len(n))
		for k, v := range yamlx.Pairs(n) {
			name := yamlx.Text(k)
			if !effects.ValidName(name) {
				return fmt.Errorf("invalid effect name %q", name)
			}
			if !slices.Contains(e.Order, name) {
				e.Order = append(e.Order, name)
			}
			spec, err := decodeEffectSpec(v)
			if err != nil {
				return fmt.Errorf("effect %q: %w", name, err)
			}
			e.Items[name] = spec
		}
		return nil
	default:
		return fmt.Errorf("effects must be an effect name, none, false, or a mapping")
	}
}

func decodeEffectSpec(n ast.Node) (EffectSpec, error) {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) {
			return EffectSpec{Off: true}, nil
		}
		if yamlx.IsBool(n) {
			return EffectSpec{Off: yamlx.Text(n) == "false"}, nil
		}
		return EffectSpec{}, fmt.Errorf("expected true, false, null, or a parameter mapping, got %q", yamlx.Text(n))
	case yamlx.Map:
		params := make(map[string]EffectVal, yamlx.Len(n))
		for pk, pv := range yamlx.Pairs(n) {
			var val EffectVal
			if err := yamlx.Decode(pv, &val); err != nil {
				return EffectSpec{}, fmt.Errorf("param %q: %w", yamlx.Text(pk), err)
			}
			params[yamlx.Text(pk)] = val
		}
		return EffectSpec{Params: maps.Clone(params)}, nil
	default:
		return EffectSpec{}, fmt.Errorf("expected true, false, null, or a parameter mapping")
	}
}
