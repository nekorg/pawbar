// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
	"github.com/nekorg/pawbar/pkg/module"
)

// HoverState and PressedState are the built-in user-interaction states,
// applied by the runtime, always last in merge priority.
const (
	HoverState   = "hover"
	PressedState = "pressed"
)

// Table resolves a module instance's style and options for any set of
// active states. It is compiled once per instance (and rebuilt on theme
// changes); resolution itself is cached per active-state combination.
//
// Merge priority, low to high:
//
//	module defaults yaml < theme.defaults < theme.modules.<name>
//	  < enclosing groups < entry base keys
//	  < active states in canonical order, each state's Block being
//	    defaults.states[s] < theme.defaults.states[s]
//	    < theme.modules.<name>.states[s] < entry.states[s]
//
// Canonical state order: condition states (Def declaration order), then
// defaults-yaml states, then config-declared user states (yaml order),
// then hover, then pressed.
type Table struct {
	def module.Def

	baseBlock   module.Block
	stateBlocks map[string]module.Block
	stateOrder  []string
	stateRank   map[string]int

	// optionNodes are re-decoded onto a fresh options struct per resolve:
	// yaml decode only touches present keys, which makes it the typed
	// partial-merge operator for module options.
	defsNode       ast.Node
	entryNode      ast.Node
	stateOptNodes  map[string][]ast.Node // low to high priority
	hasStateOption map[string]bool

	blockCache map[string]module.Block
	optsCache  map[string]any
}

// States returns the canonical state order (highest priority last).
func (t *Table) States() []string { return t.stateOrder }

// Known reports whether s is a state this instance knows about.
func (t *Table) Known(s string) bool {
	_, ok := t.stateRank[s]
	return ok
}

// key canonicalizes an active set into a cache key, dropping unknown
// states.
func (t *Table) key(active []string) (string, []string) {
	ordered := make([]string, 0, len(active))
	for _, s := range t.stateOrder {
		if contains(active, s) {
			ordered = append(ordered, s)
		}
	}
	return strings.Join(ordered, "\x00"), ordered
}

// ResolveBlock returns the style/format Block for the active states.
func (t *Table) ResolveBlock(active []string) module.Block {
	k, ordered := t.key(active)
	if b, ok := t.blockCache[k]; ok {
		return b
	}
	b := t.baseBlock
	for _, s := range ordered {
		b = t.stateBlocks[s].Over(b)
	}
	t.blockCache[k] = b
	return b
}

// ResolveOptions returns the module options struct for the active states:
// module defaults, then the entry's option keys, then each active state's
// option keys decoded on top. The result is shared per state combination;
// callers must not mutate it.
func (t *Table) ResolveOptions(active []string) (any, error) {
	if t.def.Options == nil {
		return nil, nil
	}
	k, ordered := t.key(active)
	if o, ok := t.optsCache[k]; ok {
		return o, nil
	}
	opts := t.def.Options()
	if t.defsNode != nil {
		if err := yamlx.Decode(t.defsNode, opts); err != nil {
			return nil, fmt.Errorf("default options: %s", yamlErr(err))
		}
	}
	if t.entryNode != nil {
		if err := yamlx.Decode(t.entryNode, opts); err != nil {
			return nil, fmt.Errorf("options: %s", yamlErr(err))
		}
	}
	for _, s := range ordered {
		if !t.hasStateOption[s] {
			continue
		}
		for _, n := range t.stateOptNodes[s] {
			if err := yamlx.Decode(n, opts); err != nil {
				return nil, fmt.Errorf("state %q options: %s", s, yamlErr(err))
			}
		}
	}
	t.optsCache[k] = opts
	return opts, nil
}

// OptionStates reports whether any state overrides module options (used
// by the runtime to know if a state flip needs an options swap).
func (t *Table) OptionStates() bool {
	for _, has := range t.hasStateOption {
		if has {
			return true
		}
	}
	return false
}

// buildTable compiles the cascade for one entry. defs is the module's
// shipped-defaults mapping (nil when absent or disabled); themeBlock/
// themeStates come from theme.defaults, already decoded.
func buildTable(def module.Def, entry, defs ast.Node, theme *compiledTheme,
	inherited module.Block, path string, issues *Issues,
) *Table {
	t := &Table{
		def:            def,
		stateBlocks:    make(map[string]module.Block),
		stateOptNodes:  make(map[string][]ast.Node),
		hasStateOption: make(map[string]bool),
		blockCache:     make(map[string]module.Block),
		optsCache:      make(map[string]any),
		defsNode:       defs,
		entryNode:      entry,
	}

	optTags := optionTags(def)
	entryKeys := append(append(append([]string{}, blockTags...), reservedEntryKeys...), optTags...)

	// Guard against a module options struct shadowing shared keys.
	for _, tag := range optTags {
		if contains(blockTags, tag) || contains(reservedEntryKeys, tag) {
			issues.add(path, entry,
				"module %q options struct illegally re-declares reserved key %q", def.Name, tag)
		}
	}

	// Shipped defaults use the entry schema minus the `defaults` switch.
	dpath := fmt.Sprintf("module %q defaults", def.Name)
	defsKeys := append(append(append([]string{}, blockTags...), "states", "on", "priority"), optTags...)
	checkKeys(defs, dpath, defsKeys, issues)
	defsBlock := decodeBlock(defs, dpath, issues)

	checkKeys(entry, path, entryKeys, issues)
	entryBlock := decodeBlock(entry, path, issues)
	mod := theme.module(def.Name)
	t.baseBlock = entryBlock.Over(inherited.Over(mod.block.Over(theme.block.Over(defsBlock))))

	if len(def.Placeholders) > 0 && t.baseBlock.Format == nil {
		issues.add(path, entry, "module %q needs a `format`", def.Name)
	}

	// Every declared option must be set somewhere: the shipped defaults
	// or the entry. With `defaults: false` that makes all of them manual.
	for _, tag := range optTags {
		if yamlx.Sub(defs, tag) == nil && yamlx.Sub(entry, tag) == nil {
			issues.add(path, entry, "option %q must be set (no default applies)", tag)
		}
	}

	collectStates := func(n ast.Node, path string) (map[string]ast.Node, []string) {
		n = yamlx.Sub(n, "states")
		if yamlx.IsNull(n) {
			return nil, nil
		}
		if !yamlx.IsMap(n) {
			issues.add(path+".states", n, "`states` must be a mapping")
			return nil, nil
		}
		states := map[string]ast.Node{}
		var order []string
		for k, v := range yamlx.Pairs(n) {
			states[yamlx.Text(k)] = v
			order = append(order, yamlx.Text(k))
		}
		return states, order
	}
	defsStates, defsStateOrder := collectStates(defs, dpath)
	entryStates, entryStateOrder := collectStates(entry, path)

	// A null entry state (`muted: ~`) clears everything inherited for it.
	removed := map[string]bool{}
	for s, n := range entryStates {
		if yamlx.IsNull(n) {
			removed[s] = true
			delete(entryStates, s)
		}
	}

	// Canonical order: condition states, then shipped/theme/entry user
	// states (declaration order), hover, pressed.
	seen := map[string]bool{}
	push := func(name string) {
		if !seen[name] && name != HoverState && name != PressedState {
			seen[name] = true
			t.stateOrder = append(t.stateOrder, name)
		}
	}
	for _, sd := range def.States {
		push(sd.Name)
	}
	for _, name := range defsStateOrder {
		push(name)
	}
	for _, name := range theme.stateOrder {
		push(name)
	}
	for _, name := range mod.stateOrder {
		push(name)
	}
	for _, name := range entryStateOrder {
		push(name)
	}
	t.stateOrder = append(t.stateOrder, HoverState, PressedState)

	t.stateRank = make(map[string]int, len(t.stateOrder))
	for i, s := range t.stateOrder {
		t.stateRank[s] = i
	}

	// Per-state Block cascade and option nodes.
	stateKeys := append(append([]string{}, blockTags...), optTags...)
	for _, s := range t.stateOrder {
		var b module.Block
		if removed[s] {
			t.stateBlocks[s] = b
			continue
		}
		if n, ok := defsStates[s]; ok {
			sp := fmt.Sprintf("%s.states.%s", dpath, s)
			checkKeys(n, sp, stateKeys, issues)
			b = decodeBlock(n, sp, issues)
			t.stateOptNodes[s] = append(t.stateOptNodes[s], n)
			t.hasStateOption[s] = t.hasStateOption[s] || nodeHasAnyKey(n, optTags)
		}
		if tb, ok := theme.states[s]; ok {
			b = tb.Over(b)
		}
		if mb, ok := mod.states[s]; ok {
			b = mb.Over(b)
		}
		if n, ok := entryStates[s]; ok {
			sp := fmt.Sprintf("%s.states.%s", path, s)
			checkKeys(n, sp, stateKeys, issues)
			b = decodeBlock(n, sp, issues).Over(b)
			t.stateOptNodes[s] = append(t.stateOptNodes[s], n)
			t.hasStateOption[s] = t.hasStateOption[s] || nodeHasAnyKey(n, optTags)
		}
		t.stateBlocks[s] = b
	}

	// Surface option-decode type errors at compile time rather than on
	// first state flip.
	if def.Options != nil {
		if _, err := t.ResolveOptions(nil); err != nil {
			issues.add(path, entry, "%v", err)
		}
		for s := range t.hasStateOption {
			if _, err := t.ResolveOptions([]string{s}); err != nil {
				issues.add(fmt.Sprintf("%s.states.%s", path, s), entry, "%v", err)
			}
		}
	}

	return t
}

func nodeHasAnyKey(n ast.Node, keys []string) bool {
	for k := range yamlx.Pairs(n) {
		if contains(keys, yamlx.Text(k)) {
			return true
		}
	}
	return false
}

// themeLayer is one decoded theme mapping: a block plus per-state blocks.
type themeLayer struct {
	block      module.Block
	states     map[string]module.Block
	stateOrder []string
}

// compiledTheme is theme.defaults and theme.modules decoded once per
// config load.
type compiledTheme struct {
	themeLayer
	modules map[string]themeLayer
	vars    map[string]string
}

// module returns the theme.modules layer for name, empty when unset.
func (ct *compiledTheme) module(name string) themeLayer {
	return ct.modules[name]
}

func compileTheme(t *Theme, issues *Issues) *compiledTheme {
	ct := &compiledTheme{themeLayer: compileLayer(t.Defaults, "theme.defaults", issues), vars: t.Vars}
	if t.Modules == nil {
		return ct
	}
	ct.modules = make(map[string]themeLayer)
	for k, v := range yamlx.Pairs(t.Modules) {
		name := yamlx.Text(k)
		path := "theme.modules." + name
		if _, ok := module.Lookup(name); !ok {
			hint := didYouMean(name, module.Names())
			if name == "group" {
				hint = "groups take their style where they are written"
			}
			issues.addHint("theme.modules", k, hint, "unknown module %q", name)
			continue
		}
		ct.modules[name] = compileLayer(v, path, issues)
	}
	return ct
}

// compileLayer decodes a block mapping with an optional `states:` mapping
// of blocks.
func compileLayer(n ast.Node, path string, issues *Issues) themeLayer {
	l := themeLayer{states: make(map[string]module.Block)}
	if yamlx.IsNull(n) {
		return l
	}
	allowed := append(append([]string{}, blockTags...), "states")
	checkKeys(n, path, allowed, issues)
	l.block = decodeBlock(n, path, issues)

	if sn := yamlx.Sub(n, "states"); sn != nil {
		if !yamlx.IsMap(sn) {
			issues.add(path+".states", sn, "`states` must be a mapping")
			return l
		}
		for k, v := range yamlx.Pairs(sn) {
			sp := path + ".states." + yamlx.Text(k)
			checkKeys(v, sp, blockTags, issues)
			l.states[yamlx.Text(k)] = decodeBlock(v, sp, issues)
			l.stateOrder = append(l.stateOrder, yamlx.Text(k))
		}
	}
	return l
}
