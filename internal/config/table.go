// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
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
// `when:` states, then the other user states (defaults yaml, theme, entry,
// in yaml order), then hover, then pressed.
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

	// whens are the states that switch on from data, in canonical order
	whens []tableWhen
	// condNames are the module's condition states
	condNames []string
	// refNames are what `states.x` in a `when:` reads, condNames unless set
	refNames []string
	usesMaps bool

	// item is the `item:` table of a module that draws items; it styles
	// each item over this one, the module's own box
	item *Table
	// itemLevel marks the table of an `item:` block
	itemLevel bool
	// mapNames are the module's maps, which an item's formats may read too
	mapNames []string
}

// Item returns the table for each item of a module that draws items, nil
// for any other module.
func (t *Table) Item() *Table {
	if t == nil {
		return nil
	}
	return t.item
}

type tableWhen struct {
	name string
	cond *module.Condition
}

// UsesMaps reports whether any format or tooltip of the instance reads
// `maps`, so the runtime only hands tables to the ones that look.
func (t *Table) UsesMaps() bool { return t != nil && t.usesMaps }

// IsWhen reports whether s is switched by a `when:` rather than by hand.
func (t *Table) IsWhen(s string) bool {
	for _, w := range t.whens {
		if w.name == s {
			return true
		}
	}
	return t.item != nil && t.item.IsWhen(s)
}

// WhenStates returns the `when:` states that hold for a segment's data
// under the active states. Every condition is tried; the first error is
// returned alongside the ones that held.
func (t *Table) WhenStates(active []string, data module.P) ([]string, error) {
	if len(t.whens) == 0 {
		return nil, nil
	}
	env := make(map[string]any, len(data)+1)
	for k, v := range data {
		env[k] = v
	}
	refs := t.refs()
	states := make(map[string]bool, len(refs))
	for _, s := range refs {
		states[s] = contains(active, s)
	}
	env["states"] = states
	var on []string
	var first error
	for _, w := range t.whens {
		ok, err := w.cond.Eval(env)
		if err != nil {
			if first == nil {
				first = fmt.Errorf("state %q: when: %w", w.name, err)
			}
			continue
		}
		if ok {
			on = append(on, w.name)
		}
	}
	return on, first
}

func (t *Table) refs() []string {
	if t.refNames != nil {
		return t.refNames
	}
	return t.condNames
}

// States returns the canonical state order (highest priority last), then
// the states only the items know.
func (t *Table) States() []string {
	if t.item == nil {
		return t.stateOrder
	}
	out := slices.Clone(t.stateOrder)
	for _, s := range t.item.stateOrder {
		if _, ok := t.stateRank[s]; !ok {
			out = append(out, s)
		}
	}
	return out
}

// Known reports whether s is a state this instance knows about.
func (t *Table) Known(s string) bool {
	if _, ok := t.stateRank[s]; ok {
		return true
	}
	return t.item != nil && t.item.Known(s)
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
	if p := t.def.Plugin; p != nil && p.Check != nil {
		if err := p.Check(opts); err != nil {
			return nil, err
		}
	}
	t.optsCache[k] = opts
	return opts, nil
}

// checkFixed reports state options a plugin only reads when it starts.
func checkFixed(def module.Def, state ast.Node, path string, issues *Issues) {
	if def.Plugin == nil {
		return
	}
	for _, name := range def.Plugin.Fixed {
		if n := yamlx.Sub(state, name); n != nil {
			issues.add(path+"."+name, n, "plugin %q can't change %q while it runs, so a state can't set it", def.Name, name)
		}
	}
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
	t := buildTableAt(def, entry, defs, theme, inherited, path, false, nil, issues)
	if def.Items {
		var names []string
		for _, b := range t.blocks() {
			names = append(names, b.Maps.Names()...)
		}
		// theme.defaults is for module boxes; items take only their module's
		// theme.modules.<name>.item
		it := &compiledTheme{vars: theme.vars}
		if l := theme.module(def.Name).item; l != nil {
			it.modules = map[string]themeLayer{def.Name: *l}
		}
		t.item = buildTableAt(def, yamlx.Sub(entry, "item"), yamlx.Sub(defs, "item"), it,
			module.Block{}, path+".item", true, names, issues)
	}
	return t
}

// buildTableAt builds a module's table, or with item set the table of its
// `item:` block, whose formats may also read the module's maps.
func buildTableAt(def module.Def, entry, defs ast.Node, theme *compiledTheme,
	inherited module.Block, path string, item bool, mapNames []string, issues *Issues,
) *Table {
	t := &Table{
		itemLevel:      item,
		mapNames:       mapNames,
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
	defsKeys := append(append(append([]string{}, blockTags...), "states", "on", "priority", "gap", "separator", "gap_hit"), optTags...)
	if def.Items {
		entryKeys = append(entryKeys, "item")
		defsKeys = append(defsKeys, "item")
	}
	dpath := fmt.Sprintf("module %q defaults", def.Name)
	if item {
		optTags = nil
		entryKeys = append(append([]string{}, blockTags...), "states")
		defsKeys = entryKeys
		dpath += ".item"
	}

	// Guard against a module options struct shadowing shared keys.
	for _, tag := range optTags {
		if contains(blockTags, tag) || contains(reservedEntryKeys, tag) || tag == "item" {
			issues.add(path, entry,
				"module %q options struct illegally re-declares reserved key %q", def.Name, tag)
		}
	}

	// Shipped defaults use the entry schema minus the `defaults` switch.
	checkKeys(defs, dpath, defsKeys, issues)
	defsBlock := decodeBlock(defs, dpath, issues)

	checkKeys(entry, path, entryKeys, issues)
	entryBlock := decodeBlock(entry, path, issues)
	mod := theme.module(def.Name)
	t.baseBlock = entryBlock.Over(inherited.Over(mod.block.Over(theme.block.Over(defsBlock)))).Settled()

	if !item && len(def.Placeholders) > 0 && t.baseBlock.Format == nil {
		issues.add(path, entry, "module %q needs a `format`", def.Name)
	}

	// Every declared option must be set somewhere: the shipped defaults
	// or the entry. With `defaults: false` that makes all of them manual.
	for _, tag := range optTags {
		if yamlx.IsNull(yamlx.Sub(defs, tag)) && yamlx.IsNull(yamlx.Sub(entry, tag)) {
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
	// states (declaration order), hover, pressed. an item module's
	// condition states are its items', the box has none.
	conds := def.States
	perItem := map[string]bool{}
	if def.Items && !item {
		conds = nil
		misplaced := func(p string, n ast.Node, hint, name string) {
			issues.addHint(p, n, hint, "%q is a state of each item of %q, not of the module", name, def.Name)
		}
		for _, sd := range def.States {
			perItem[sd.Name] = true
			if n, ok := defsStates[sd.Name]; ok {
				misplaced(dpath+".states."+sd.Name, n, "put it under item.states", sd.Name)
			}
			if n := yamlx.Sub(yamlx.Sub(entry, "states"), sd.Name); n != nil {
				misplaced(path+".states."+sd.Name, n, "put it under item.states", sd.Name)
			}
		}
	}
	seen := map[string]bool{}
	push := func(name string) {
		if !seen[name] && !perItem[name] && name != HoverState && name != PressedState {
			seen[name] = true
			t.stateOrder = append(t.stateOrder, name)
		}
	}
	for _, sd := range conds {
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
	for _, sd := range conds {
		t.condNames = append(t.condNames, sd.Name)
	}
	if def.Items && !item {
		// the box has no data, a `when:` here sees the module's own states
		t.refNames = []string{}
		for _, s := range t.stateOrder {
			if !contains(t.refNames, s) {
				t.refNames = append(t.refNames, s)
			}
		}
		t.refNames = append(t.refNames, HoverState, PressedState)
	}
	t.compileWhens(def, defsStates, mod, entryStates, removed, optTags, dpath, path, issues)
	t.stateOrder = append(t.stateOrder, HoverState, PressedState)

	t.stateRank = make(map[string]int, len(t.stateOrder))
	for i, s := range t.stateOrder {
		t.stateRank[s] = i
	}

	// Per-state Block cascade and option nodes.
	stateKeys := append(append([]string{}, blockTags...), append(optTags, "when")...)
	for _, s := range t.stateOrder {
		var b module.Block
		if removed[s] {
			t.stateBlocks[s] = b
			continue
		}
		if n, ok := defsStates[s]; ok {
			sp := fmt.Sprintf("%s.states.%s", dpath, s)
			checkKeys(n, sp, stateKeys, issues)
			checkFixed(def, n, sp, issues)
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
			checkFixed(def, n, sp, issues)
			b = decodeBlock(n, sp, issues).Over(b)
			t.stateOptNodes[s] = append(t.stateOptNodes[s], n)
			t.hasStateOption[s] = t.hasStateOption[s] || nodeHasAnyKey(n, optTags)
		}
		t.stateBlocks[s] = b.Settled()
	}

	t.checkFormats(path, entry, theme.vars, issues)
	if def.Items && !item {
		checkAttached(def, defs, dpath, issues)
		checkAttached(def, entry, path, issues)
	}

	// Surface option-decode type errors at compile time rather than on
	// first state flip.
	if !item && def.Options != nil {
		// every state decodes on top of the entry, so a bad entry would
		// fail once per state
		if _, err := t.ResolveOptions(nil); err != nil {
			issues.add(path, entry, "%v", err)
		} else {
			for _, s := range slices.Sorted(maps.Keys(t.hasStateOption)) {
				if !t.hasStateOption[s] {
					continue
				}
				if _, err := t.ResolveOptions([]string{s}); err != nil {
					issues.add(fmt.Sprintf("%s.states.%s", path, s), entry, "%v", err)
				}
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
	// whens are the states' `when:` nodes, theme.modules only
	whens map[string]ast.Node
	// item is theme.modules.<name>.item, for a module that draws items
	item *themeLayer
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
	ct := &compiledTheme{themeLayer: compileLayer(t.Defaults, "theme.defaults", false, false, issues), vars: t.Vars}
	if t.Modules == nil {
		return ct
	}
	ct.modules = make(map[string]themeLayer)
	for k, v := range yamlx.Pairs(t.Modules) {
		name := yamlx.Text(k)
		path := "theme.modules." + name
		def, ok := module.Lookup(name)
		if !ok {
			hint := didYouMean(name, module.Names())
			if name == "group" {
				hint = "groups take their style where they are written"
			}
			issues.addHint("theme.modules", k, hint, "unknown module %q", name)
			continue
		}
		l := compileLayer(v, path, true, def.Items, issues)
		if def.Items {
			checkAttached(def, v, path, issues)
			for _, sd := range def.States {
				if n := yamlx.Sub(yamlx.Sub(v, "states"), sd.Name); n != nil {
					issues.addHint(path+".states."+sd.Name, n, "put it under "+path+".item.states",
						"%q is a state of each item of %q, not of the module", sd.Name, name)
				}
			}
			il := compileLayer(yamlx.Sub(v, "item"), path+".item", true, false, issues)
			l.item = &il
		}
		ct.modules[name] = l
	}
	return ct
}

// compileLayer decodes a block mapping with an optional `states:` mapping
// of blocks. Only a layer for one module can test its data with `when:`.
func compileLayer(n ast.Node, path string, allowWhen, items bool, issues *Issues) themeLayer {
	l := themeLayer{states: make(map[string]module.Block), whens: map[string]ast.Node{}}
	if yamlx.IsNull(n) {
		return l
	}
	allowed := append(append([]string{}, blockTags...), "states")
	if items {
		allowed = append(allowed, "item")
	}
	checkKeys(n, path, allowed, issues)
	l.block = decodeBlock(n, path, issues)

	if sn := yamlx.Sub(n, "states"); sn != nil {
		if !yamlx.IsMap(sn) {
			issues.add(path+".states", sn, "`states` must be a mapping")
			return l
		}
		for k, v := range yamlx.Pairs(sn) {
			sp := path + ".states." + yamlx.Text(k)
			if wn := yamlx.Sub(v, "when"); wn != nil {
				if allowWhen {
					l.whens[yamlx.Text(k)] = wn
				} else {
					issues.addHint(sp, wn, "put it under theme.modules.<name>",
						"theme.defaults states go on every module, so they can't test data with `when:`")
				}
			}
			checkKeys(v, sp, append(append([]string{}, blockTags...), "when"), issues)
			l.states[yamlx.Text(k)] = decodeBlock(v, sp, issues)
			l.stateOrder = append(l.stateOrder, yamlx.Text(k))
		}
	}
	return l
}

// compileWhens compiles every state's `when:`, the highest layer's winning,
// and moves those states right after the condition states.
func (t *Table) compileWhens(def module.Def, defsStates map[string]ast.Node, mod themeLayer,
	entryStates map[string]ast.Node, removed map[string]bool, optTags []string,
	dpath, path string, issues *Issues,
) {
	type src struct {
		node ast.Node
		path string
	}
	whens := map[string]src{}
	for s, n := range defsStates {
		if w := yamlx.Sub(n, "when"); w != nil {
			whens[s] = src{w, dpath + ".states." + s + ".when"}
		}
	}
	tpath := "theme.modules." + def.Name
	if t.itemLevel {
		tpath += ".item"
	}
	for s, w := range mod.whens {
		whens[s] = src{w, tpath + ".states." + s + ".when"}
	}
	for s, n := range entryStates {
		if w := yamlx.Sub(n, "when"); w != nil {
			whens[s] = src{w, path + ".states." + s + ".when"}
		}
	}
	if len(whens) == 0 {
		return
	}

	var rest []string
	var moved []string
	for _, s := range t.stateOrder {
		w, ok := whens[s]
		if !ok || removed[s] || contains(t.condNames, s) {
			if ok && contains(t.condNames, s) {
				issues.add(w.path, w.node, "module %q turns %q on itself, it can't take a `when:`", def.Name, s)
			}
			rest = append(rest, s)
			continue
		}
		if nodeHasAnyKey(defsStates[s], optTags) || nodeHasAnyKey(entryStates[s], optTags) {
			issues.add(w.path, w.node, "a `when:` state can't set module options: they are settled before there is data to test")
			rest = append(rest, s)
			continue
		}
		if !yamlx.IsString(w.node) {
			issues.add(w.path, w.node, "`when:` takes an expression, like `vol > 80`")
			rest = append(rest, s)
			continue
		}
		cond, err := module.CompileCondition(yamlx.Text(w.node))
		if err != nil {
			issues.add(w.path, w.node, "%v", err)
			rest = append(rest, s)
			continue
		}
		bad := false
		for _, ref := range cond.Refs("states") {
			if !contains(t.refs(), ref) {
				issues.addHint(w.path, w.node, didYouMean(ref, t.refs()),
					"module %q has no condition state %q", def.Name, ref)
				bad = true
			}
		}
		if def.Items && !t.itemLevel {
			for _, v := range cond.Vars() {
				if v != "states" {
					issues.addHint(w.path, w.node, "test it under item.states",
						"the %q module itself has no data: `when:` here sees only `states`, %q is an item's", def.Name, v)
					bad = true
				}
			}
		} else if !def.OpenData {
			var known []string
			for _, p := range def.Placeholders {
				known = append(known, p.Name)
			}
			for _, v := range cond.Vars() {
				if v != "states" && v != "maps" && !contains(known, v) {
					issues.addHint(w.path, w.node, didYouMean(v, known), "module %q has no placeholder %q", def.Name, v)
					bad = true
				}
			}
		}
		if len(cond.Refs("maps")) > 0 {
			issues.add(w.path, w.node, "`when:` sees placeholders and `states`, not `maps`")
			bad = true
		}
		if bad {
			rest = append(rest, s)
			continue
		}
		t.whens = append(t.whens, tableWhen{name: s, cond: cond})
		moved = append(moved, s)
	}
	conds := len(t.condNames)
	order := append([]string{}, rest[:conds]...)
	order = append(order, moved...)
	t.stateOrder = append(order, rest[conds:]...)
}

func checkAttached(def module.Def, n ast.Node, path string, issues *Issues) {
	if len(def.AttachedEffects) == 0 {
		return
	}
	check := func(node ast.Node, p string) {
		fx := yamlx.Sub(node, "effects")
		report := func(k ast.Node) {
			if name := yamlx.KeyText(k); contains(def.AttachedEffects, name) {
				issues.addHint(p+".effects."+name, k, "set it under item.effects",
					"%q is drawn on each item of %q, not on the module", name, def.Name)
			}
		}
		if yamlx.IsString(fx) {
			report(fx)
		}
		for k := range yamlx.Pairs(fx) {
			report(k)
		}
	}
	check(n, path)
	for k, v := range yamlx.Pairs(yamlx.Sub(n, "states")) {
		check(v, path+".states."+yamlx.Text(k))
	}
}

// blocks are the base block and every state's.
func (t *Table) blocks() []module.Block {
	out := []module.Block{t.baseBlock}
	for _, s := range t.stateOrder {
		out = append(out, t.stateBlocks[s])
	}
	return out
}

// checkFormats catches a format reading a placeholder the module doesn't
// provide, a table nothing defines or a tag with an unknown color, and notes
// whether any format reads `maps` at all.
func (t *Table) checkFormats(path string, entry ast.Node, vars map[string]string, issues *Issues) {
	blocks := t.blocks()
	defined := slices.Clone(t.mapNames)
	var formats []*module.Format
	for _, b := range blocks {
		for _, name := range b.Maps.Names() {
			if !contains(defined, name) {
				defined = append(defined, name)
			}
		}
		if b.Format != nil {
			formats = append(formats, b.Format)
		}
		if b.Tooltip != nil && b.Tooltip.Format != nil {
			formats = append(formats, b.Tooltip.Format)
		}
	}
	known := []string{"maps"}
	for _, p := range t.def.Placeholders {
		known = append(known, p.Name)
	}
	reported := map[string]bool{}
	for _, f := range formats {
		for _, name := range f.Placeholders() {
			if t.def.OpenData || contains(known, name) || reported[name] {
				continue
			}
			reported[name] = true
			issues.addHint(path, entry, didYouMean(name, known[1:]), "module %q has no placeholder %q", t.def.Name, name)
		}
		for _, use := range f.BadSpecs(t.def.Placeholders) {
			if name, spec, _ := strings.Cut(use, ":"); !reported[use] {
				reported[use] = true
				issues.add(path, entry, "%q isn't a number, the format %q doesn't fit it", name, spec)
			}
		}
		if contains(f.Placeholders(), "maps") {
			t.usesMaps = true
		}
		for _, ref := range f.Refs("maps") {
			if !contains(defined, ref) {
				issues.addHint(path, entry, didYouMean(ref, defined), "no map %q is defined for this module", ref)
			}
		}
	}
	checkTagColors(path, entry, vars, issues, formats...)
}

func checkTagColors(path string, n ast.Node, vars map[string]string, issues *Issues, formats ...*module.Format) {
	reported := map[string]bool{}
	for _, f := range formats {
		for _, c := range f.BadColors(vars) {
			if reported[c] {
				continue
			}
			reported[c] = true
			hint := didYouMean(strings.TrimPrefix(c, "@"), slices.Sorted(maps.Keys(vars)))
			issues.addHint(path, n, hint, "unrecognised color %q in a style tag", c)
		}
	}
}
