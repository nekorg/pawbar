// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"maps"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// Maps are named lookup tables that expressions read as maps.name[key].
// They cascade like effects: a layer adds tables and keys to the ones
// below, `name: ~` drops a table and `maps: ~` drops them all.
type Maps struct {
	Clear bool
	// a nil table is an explicit `name: ~`
	Tables map[string]map[string]any
}

// UnmarshalYAML decodes a mapping of tables of scalars.
func (m *Maps) UnmarshalYAML(n ast.Node) error {
	*m = Maps{}
	if yamlx.IsNull(n) {
		m.Clear = true
		return nil
	}
	if !yamlx.IsMap(n) {
		return fmt.Errorf("maps must be a mapping of name: { key: value }")
	}
	m.Tables = make(map[string]map[string]any, yamlx.Len(n))
	for k, v := range yamlx.Pairs(n) {
		name := yamlx.Text(k)
		if yamlx.IsNull(v) {
			m.Tables[name] = nil
			continue
		}
		if !yamlx.IsMap(v) {
			return fmt.Errorf("map %q must be a mapping of key: value", name)
		}
		table := make(map[string]any, yamlx.Len(v))
		for kk, vv := range yamlx.Pairs(v) {
			if yamlx.IsNull(vv) {
				table[yamlx.Text(kk)] = nil
				continue
			}
			if !yamlx.IsScalar(vv) {
				return fmt.Errorf("map %q: %q must be text, a number or a bool", name, yamlx.Text(kk))
			}
			var x any
			if err := yamlx.Decode(vv, &x); err != nil {
				return fmt.Errorf("map %q: %q: %w", name, yamlx.Text(kk), err)
			}
			table[yamlx.Text(kk)] = x
		}
		m.Tables[name] = table
	}
	return nil
}

// Over layers m on top of base.
func (m *Maps) Over(base *Maps) *Maps {
	if m == nil {
		return base
	}
	if m.Clear || base == nil {
		return m.clone()
	}
	out := base.clone()
	for name, t := range m.Tables {
		if t == nil {
			delete(out.Tables, name)
			continue
		}
		if out.Tables[name] == nil {
			out.Tables[name] = maps.Clone(t)
			continue
		}
		maps.Copy(out.Tables[name], t)
	}
	return out
}

func (m *Maps) clone() *Maps {
	out := &Maps{Tables: make(map[string]map[string]any, len(m.Tables))}
	for name, t := range m.Tables {
		if t != nil {
			out.Tables[name] = maps.Clone(t)
		}
	}
	return out
}

// Env is the value expressions see as `maps`, never nil so a lookup on a
// missing table falls through `??`.
func (m *Maps) Env() map[string]map[string]any {
	if m == nil || m.Tables == nil {
		return map[string]map[string]any{}
	}
	return m.Tables
}

// Names lists the tables m defines.
func (m *Maps) Names() []string {
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(m.Tables))
	for name, t := range m.Tables {
		if t != nil {
			out = append(out, name)
		}
	}
	return out
}
