// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// EffectMsg is the P7a wire payload for out-of-process modules controlling a
// shader effect handle. Within one message fields apply in order: Drop, Use,
// Set, Color, Bulk, State, Trigger.
type EffectMsg struct {
	ID      int                  `json:"id"`
	Use     string               `json:"use,omitempty"`
	Drop    bool                 `json:"drop,omitempty"`
	Set     map[string][]float64 `json:"set,omitempty"`
	Color   map[string]string    `json:"color,omitempty"`
	Bulk    map[string][]byte    `json:"bulk,omitempty"`
	State   map[string][]float64 `json:"state,omitempty"`
	Trigger bool                 `json:"trigger,omitempty"`
}

// EffectTable holds one out-of-process module's shader handles keyed by its
// own positive integer ids.
type EffectTable struct {
	ctx     *CtxCore
	handles map[int]*Effect
}

// NewEffectTable creates an empty wire effect table bound to ctx.
func NewEffectTable(ctx Context) *EffectTable {
	return &EffectTable{ctx: ctx.Core(), handles: map[int]*Effect{}}
}

// Apply executes one wire message against the table.
func (t *EffectTable) Apply(m EffectMsg) error {
	if m.ID <= 0 {
		return fmt.Errorf("effect wire: id must be positive, got %d", m.ID)
	}
	if m.Drop {
		delete(t.handles, m.ID)
		return nil
	}
	if m.Use != "" {
		t.handles[m.ID] = t.ctx.Effect(m.Use)
	}
	fx, ok := t.handles[m.ID]
	if !ok {
		return fmt.Errorf("effect wire: unknown handle %d", m.ID)
	}
	for _, k := range slices.Sorted(maps.Keys(m.Set)) {
		fx.Set(k, m.Set[k]...)
	}
	for _, k := range slices.Sorted(maps.Keys(m.Color)) {
		r, g, b, a, err := parseHexColor(m.Color[k])
		if err != nil {
			return fmt.Errorf("effect wire: %s: %w", k, err)
		}
		if fx.inst != nil {
			fx.fail(fx.inst.Params.SetColor(k, r, g, b, a))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(m.Bulk)) {
		fx.Bulk(k, m.Bulk[k])
	}
	for _, k := range slices.Sorted(maps.Keys(m.State)) {
		fx.SetState(k, m.State[k]...)
	}
	if m.Trigger {
		fx.Trigger()
	}
	return nil
}

// Use resolves a segment's effect handle ids into SegOpts.
func (t *EffectTable) Use(ids []int) ([]SegOpt, error) {
	opts := make([]SegOpt, 0, len(ids))
	for _, id := range ids {
		fx, ok := t.handles[id]
		if !ok {
			return nil, fmt.Errorf("effect wire: unknown handle %d", id)
		}
		opts = append(opts, Use(fx))
	}
	return opts, nil
}

func parseHexColor(s string) (r, g, b, a float64, err error) {
	if len(s) != 7 && len(s) != 9 || s[0] != '#' {
		return 0, 0, 0, 0, fmt.Errorf("color %q must be #rrggbb or #rrggbbaa", s)
	}
	hexByte := func(i int) (float64, error) {
		v, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			return 0, fmt.Errorf("color %q: invalid hex", s)
		}
		return float64(v) / 255, nil
	}
	if r, err = hexByte(1); err != nil {
		return
	}
	if g, err = hexByte(3); err != nil {
		return
	}
	if b, err = hexByte(5); err != nil {
		return
	}
	a = 1
	if len(s) == 9 {
		if a, err = hexByte(7); err != nil {
			return
		}
	}
	return r, g, b, a, nil
}
