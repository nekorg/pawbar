// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/module"
)

// EffectUse is an effect with the values a plugin gave it.
type EffectUse struct {
	Name   string
	Values map[string]EffectValue
}

func (u EffectUse) String() string {
	var vals []string
	for _, k := range slices.Sorted(maps.Keys(u.Values)) {
		vals = append(vals, k+"="+u.Values[k].String())
	}
	return u.Name + "(" + strings.Join(vals, " ") + ")"
}

// EffectValue is numbers, or text: a color, or base64 for a Bulk.
type EffectValue struct {
	Nums []float64
	Text string
}

func (v EffectValue) String() string {
	if v.Text != "" {
		return v.Text
	}
	return strings.Trim(fmt.Sprint(v.Nums), "[]")
}

// fire is a trigger message.
type fire struct {
	item string
	EffectUse
}

var colorRe = regexp.MustCompile(`^(#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?|@[a-z][a-z0-9_-]*)$`)

var builtins = func() func(string) (effects.Decl, bool) {
	decls := map[string]effects.Decl{}
	names := map[string][]byte{}
	for _, e := range effects.Builtins() {
		names[e.Name] = e.Source
	}
	return func(name string) (effects.Decl, bool) {
		src, ok := names[name]
		if !ok {
			return effects.Decl{}, false
		}
		d, known := decls[name]
		if !known {
			d, _ = effects.SourceDecl(src)
			decls[name] = d
		}
		return d, true
	}
}()

func effectsDir(dir string) string { return filepath.Join(dir, "effects") }

// findEffects checks the manifest's list against what is there.
func (m *Manifest) findEffects(n ast.Node) error {
	m.decls = map[string]effects.Decl{}
	own, problems := effects.Discover(effectsDir(m.Dir))
	for _, p := range problems {
		m.warnf(nil, "%v", p)
	}
	unlisted := map[string]bool{}
	for _, e := range own {
		unlisted[e.Name] = true
	}
	for _, name := range m.Effects {
		if !effects.ValidName(name) {
			return bad(n, "effect %q: not a name an effect can have", name)
		}
		if short, mine := strings.CutPrefix(name, m.Name+"."); mine {
			i := slices.IndexFunc(own, func(e effects.Effect) bool { return e.Name == short })
			if i < 0 {
				return bad(n, "effect %q: there is no effects/%s.slang", name, short)
			}
			delete(unlisted, short)
			if d, ok := effects.SourceDecl(own[i].Source); ok {
				m.decls[name] = d
			}
			continue
		}
		if d, ok := builtins(name); ok {
			m.decls[name] = d
			continue
		}
		if unlisted[name] {
			return bad(n, "effect %q: your own is called %s.%s", name, m.Name, name)
		}
		m.warnf(n, "effect %q is not one of pawbar's, it only works for people who have it", name)
	}
	for _, name := range slices.Sorted(maps.Keys(unlisted)) {
		m.warnf(n, "effects/%s.slang is not used, list %s.%s under effects", name, m.Name, name)
	}
	return nil
}

// OwnEffects are the shaders the plugins found last bring along.
func OwnEffects() (own []effects.Effect, problems []effects.Problem) {
	for _, name := range module.Names() {
		d, _ := module.Lookup(name)
		if d.Plugin == nil || d.Plugin.Problem != "" {
			continue
		}
		found, bad := effects.Discover(effectsDir(d.Plugin.Dir))
		problems = append(problems, bad...)
		for _, e := range found {
			e.Name = name + "." + e.Name
			own = append(own, e)
		}
	}
	return own, problems
}

func (p *parser) effects(raw fields) []EffectUse {
	v, ok := raw["effects"]
	if !ok || v == nil {
		return nil
	}
	f, ok := v.(fields)
	if !ok {
		p.warn(`effects must be an object, {"meter": {"level": 0.4}}`)
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(f)) {
		if !slices.Contains(p.m.Effects, name) {
			p.warn("effect %q is not in %s%s", name, ManifestName, among("effects", p.m.Effects))
		}
	}
	// drawn in the manifest's order, json has none
	var out []EffectUse
	for _, name := range p.m.Effects {
		if v, ok := f[name]; ok {
			out = append(out, EffectUse{Name: name, Values: p.values(name, v)})
		}
	}
	return out
}

func (p *parser) trigger(raw fields) *fire {
	name := p.text(raw, "effect")
	if !slices.Contains(p.m.Effects, name) {
		p.warn("trigger: effect %q is not in %s%s", name, ManifestName, among("effects", p.m.Effects))
		return nil
	}
	f := &fire{item: p.text(raw, "item"), EffectUse: EffectUse{Name: name, Values: p.values(name, raw["set"])}}
	if p.m.Items && f.item == "" {
		p.warn(`trigger without "item"`)
		return nil
	}
	return f
}

func (p *parser) values(name string, v any) map[string]EffectValue {
	if v == nil {
		return nil
	}
	f, ok := v.(fields)
	if !ok {
		p.warn("effect %s: its values must be an object", name)
		return nil
	}
	decl, known := p.m.decls[name]
	out := make(map[string]EffectValue, len(f))
	for _, key := range slices.Sorted(maps.Keys(f)) {
		val, err := effectValue(f[key])
		if err == nil && known {
			err = val.check(&decl, key)
		}
		if err != nil {
			p.warn("effect %s: %s: %v", name, key, err)
			continue
		}
		out[key] = val
	}
	return out
}

func effectValue(v any) (EffectValue, error) {
	num := func(v any) (float64, bool) {
		switch x := v.(type) {
		case bool:
			if x {
				return 1, true
			}
			return 0, true
		case json.Number:
			f, err := x.Float64()
			return f, err == nil
		}
		return 0, false
	}
	list, ok := v.([]any)
	if !ok {
		if s, ok := v.(string); ok {
			return EffectValue{Text: s}, nil
		}
		list = []any{v}
	}
	out := EffectValue{}
	for _, e := range list {
		f, ok := num(e)
		if !ok {
			return out, fmt.Errorf("must be a number, a list of numbers, a color or base64")
		}
		out.Nums = append(out.Nums, f)
	}
	return out, nil
}

func writable(f effects.StateField) bool {
	return f.Mode == effects.SetOnce || f.Mode == effects.Target
}

// check says what is wrong with v as the value for key.
func (v EffectValue) check(d *effects.Decl, key string) error {
	n := 0
	if q, ok := d.Param(key); ok {
		n = q.N
		if q.Kind == effects.Bulk {
			if _, err := base64.StdEncoding.DecodeString(v.Text); err != nil || v.Nums != nil {
				return fmt.Errorf("must be base64")
			}
			return nil
		}
		if v.Nums == nil {
			if !colorRe.MatchString(v.Text) {
				return fmt.Errorf("%q is not a color, write #rrggbb", v.Text)
			}
			if n < 3 {
				return fmt.Errorf("is not a color")
			}
			return nil
		}
	} else if f, ok := d.Field(key); ok && writable(f) {
		n = f.N
	} else {
		var names []string
		for _, q := range d.Params {
			names = append(names, q.Name)
		}
		for _, f := range d.State {
			if writable(f) {
				names = append(names, f.Name)
			}
		}
		return fmt.Errorf("the effect has no such value%s", among("any", names))
	}
	if len(v.Nums) != n {
		return fmt.Errorf("takes %d numbers, got %d", n, len(v.Nums))
	}
	return nil
}

// set writes a parameter.
func (v EffectValue) set(p effects.Params, key string) error {
	if q, ok := p.Decl().Param(key); ok && q.Kind == effects.Bulk {
		b, err := base64.StdEncoding.DecodeString(v.Text)
		if err != nil {
			return fmt.Errorf("%s must be base64", key)
		}
		return p.SetBulk(key, b)
	}
	switch {
	case v.Nums != nil:
		return p.Set(key, v.Nums...)
	case strings.HasPrefix(v.Text, "@"):
		return p.SetTheme(key, v.Text)
	}
	return p.SetColorHex(key, v.Text)
}

type fxKey struct{ item, name string }

// painted is one bar's effects of a plugin, kept from render to render so
// that what eases can ease.
type painted struct {
	ctx    *module.CtxCore
	inst   *effects.Instances
	fired  map[fxKey]*fired
	waits  []fire
	used   map[fxKey]bool
	warned map[string]bool
	// eased are the Target fields the plugin has set
	eased map[fxKey]map[string]bool
}

// fired is a trigger that still has values to say.
type fired struct {
	EffectUse
	until time.Time
	// render is the one it came after, for effects that don't end
	render *Render
}

func (p *painted) warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if p.warned[msg] || len(p.warned) >= maxNotes {
		return
	}
	if p.warned == nil {
		p.warned = map[string]bool{}
	}
	p.warned[msg] = true
	p.ctx.Log("%s", msg)
}

// begin starts one render and reports whether there are effects at all.
func (p *painted) begin(r *Render) bool {
	set := p.ctx.EffectSet()
	if set == nil {
		p.inst, p.waits, p.fired, p.eased = nil, nil, nil, nil
		return false
	}
	if p.inst == nil || p.inst.Set() != set {
		p.inst = effects.NewInstances(set)
		p.fired, p.eased = map[fxKey]*fired{}, map[fxKey]map[string]bool{}
	}
	p.used = map[fxKey]bool{}
	now := time.Now()
	for k, f := range p.fired {
		if f.render != nil && f.render != r || f.render == nil && now.After(f.until) {
			delete(p.fired, k)
		}
	}
	return true
}

// item settles the effects of one item.
func (p *painted) item(man *Manifest, r *Render, it Item) []module.Applied {
	var out []module.Applied
	for _, name := range man.Effects {
		k := fxKey{it.ID, name}
		i := slices.IndexFunc(it.Effects, func(u EffectUse) bool { return u.Name == name })
		fire := slices.IndexFunc(p.waits, func(f fire) bool { return f.item == it.ID && f.Name == name })
		if i < 0 && fire < 0 && p.fired[k] == nil {
			continue
		}
		in, made, ok := p.inst.Get(it.ID, name)
		if !ok {
			if !p.inst.Set().Missing(name) {
				p.warn("effect %q is not loaded, restart pawbar to load new ones", name)
			}
			continue
		}
		decl := in.Params.Decl()
		if made && decl.Trigger > 0 {
			in.Start = time.Time{}
		}
		if i < 0 && decl.Trigger == 0 {
			p.warn("trigger: %s does not end by itself, so it has to be in the render too", name)
			continue
		}
		p.used[k] = true
		if i >= 0 {
			p.state(k, in, it.Effects[i].Values)
		}
		for j := range p.waits {
			f := p.waits[j]
			if f.item != it.ID || f.Name != name {
				continue
			}
			in.Start = time.Now()
			for key, v := range f.Values {
				if module.IsStateParam(in.Params, key) {
					p.check(name, in.Params.SetState(key, v.Nums...))
				}
			}
			p.fired[k] = &fired{EffectUse: f.EffectUse, render: r}
			if decl.Trigger > 0 {
				p.fired[k].render = nil
				p.fired[k].until = in.Start.Add(time.Duration(decl.Trigger+decl.Linger) * time.Millisecond)
			}
		}
		snap := in.Params.Snapshot()
		put := func(vals map[string]EffectValue) {
			for key, v := range vals {
				if !module.IsStateParam(snap, key) {
					p.check(name, v.set(snap, key))
				}
			}
		}
		if i >= 0 {
			put(it.Effects[i].Values)
		}
		if f := p.fired[k]; f != nil {
			put(f.Values)
		}
		out = append(out, module.ApplyParams(snap, in.Start))
	}
	return out
}

// state passes on the State fields of a render. A render says everything, so
// an eased field it leaves out goes back to where it started.
func (p *painted) state(k fxKey, in *effects.Instance, vals map[string]EffectValue) {
	for key, v := range vals {
		if module.IsStateParam(in.Params, key) {
			p.check(k.name, in.Params.SetStateIfChanged(key, v.Nums...))
			if f, _ := in.Params.Decl().Field(key); f.Mode == effects.Target {
				if p.eased[k] == nil {
					p.eased[k] = map[string]bool{}
				}
				p.eased[k][key] = true
			}
		}
	}
	for key := range p.eased[k] {
		if _, ok := vals[key]; ok {
			continue
		}
		f, _ := in.Params.Decl().Field(key)
		p.check(k.name, in.Params.SetStateIfChanged(key, slices.Repeat([]float64{f.Default}, f.N)...))
	}
}

func (p *painted) check(name string, err error) {
	if err != nil {
		p.warn("effect %s: %v", name, err)
	}
}

// end forgets the effects this render no longer has.
func (p *painted) end() {
	p.waits = nil
	if p.inst == nil {
		return
	}
	p.inst.Keep(func(key, name string) bool { return p.used[fxKey{key, name}] })
	for k := range p.eased {
		if !p.used[k] {
			delete(p.eased, k)
		}
	}
}
