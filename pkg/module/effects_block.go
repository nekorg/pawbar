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

	"github.com/nekorg/pawbar/internal/effects"
	"gopkg.in/yaml.v3"
)

var effectColorRe = regexp.MustCompile(`^(@[a-z][a-z0-9_-]*|#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?)$`)

// EffectVal is one shader parameter value decoded from YAML: a number, bool,
// 1 to 4 element number vector, or colour string ("#rrggbb[aa]" / "@name").
type EffectVal struct {
	Nums  []float64
	Color string
}

// Equal reports whether a and b hold the same parameter value.
func (a EffectVal) Equal(b EffectVal) bool {
	return a.Color == b.Color && slices.Equal(a.Nums, b.Nums)
}

// Apply writes v into param on p.
func (v EffectVal) Apply(p effects.Params, param string) error {
	if v.Color != "" {
		if strings.HasPrefix(v.Color, "@") {
			return p.SetTheme(param, v.Color)
		}
		return p.SetColorHex(param, v.Color)
	}
	return p.Set(param, v.Nums...)
}

// UnmarshalYAML decodes a scalar number, bool, colour string, or numeric
// sequence (length 1 to 4).
func (v *EffectVal) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!bool" {
			if n.Value == "true" {
				v.Nums = []float64{1}
			} else {
				v.Nums = []float64{0}
			}
			return nil
		}
		if n.Tag == "!!int" || n.Tag == "!!float" {
			f, err := strconv.ParseFloat(n.Value, 64)
			if err != nil {
				return fmt.Errorf("invalid number %q", n.Value)
			}
			v.Nums = []float64{f}
			return nil
		}
		if n.Tag == "!!str" && effectColorRe.MatchString(n.Value) {
			v.Color = n.Value
			return nil
		}
		return fmt.Errorf("expected number, bool, vector, or colour (#rrggbb / @name), got %q", n.Value)
	case yaml.SequenceNode:
		if len(n.Content) < 1 || len(n.Content) > 4 {
			return fmt.Errorf("vector must have 1 to 4 elements, got %d", len(n.Content))
		}
		nums := make([]float64, len(n.Content))
		for i, el := range n.Content {
			if el.Kind != yaml.ScalarNode {
				return fmt.Errorf("vector element %d must be a number or bool", i)
			}
			switch el.Tag {
			case "!!bool":
				if el.Value == "true" {
					nums[i] = 1
				}
			case "!!int", "!!float":
				f, err := strconv.ParseFloat(el.Value, 64)
				if err != nil {
					return fmt.Errorf("vector element %d: invalid number %q", i, el.Value)
				}
				nums[i] = f
			default:
				return fmt.Errorf("vector element %d: expected number or bool, got %q", i, el.Value)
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
			out.Params[k] = EffectVal{Nums: slices.Clone(v.Nums), Color: v.Color}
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
					merged.Params[k] = EffectVal{Nums: slices.Clone(v.Nums), Color: v.Color}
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
func (e *Effects) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" || (n.Tag == "!!bool" && n.Value == "false") || (n.Tag == "!!str" && (n.Value == "none" || n.Value == "")) {
			e.Clear = true
			return nil
		}
		if n.Tag != "!!str" {
			return fmt.Errorf("effects must be an effect name, none, false, or a mapping")
		}
		if !effects.ValidName(n.Value) {
			return fmt.Errorf("invalid effect name %q", n.Value)
		}
		e.Order = []string{n.Value}
		e.Items = map[string]EffectSpec{n.Value: {}}
		return nil
	case yaml.MappingNode:
		e.Items = make(map[string]EffectSpec, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			name := k.Value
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

func decodeEffectSpec(n *yaml.Node) (EffectSpec, error) {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			return EffectSpec{Off: true}, nil
		}
		if n.Tag == "!!bool" {
			return EffectSpec{Off: n.Value == "false"}, nil
		}
		return EffectSpec{}, fmt.Errorf("expected true, false, null, or a parameter mapping, got %q", n.Value)
	case yaml.MappingNode:
		params := make(map[string]EffectVal, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			pk, pv := n.Content[i], n.Content[i+1]
			var val EffectVal
			if err := pv.Decode(&val); err != nil {
				return EffectSpec{}, fmt.Errorf("param %q: %w", pk.Value, err)
			}
			params[pk.Value] = val
		}
		return EffectSpec{Params: maps.Clone(params)}, nil
	default:
		return EffectSpec{}, fmt.Errorf("expected true, false, null, or a parameter mapping")
	}
}
