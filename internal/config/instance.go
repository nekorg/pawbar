// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"slices"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
	"go.rockorager.dev/vaxis"
)

// Instance is one compiled module slot: everything the runtime needs to
// start (or refuse to start) the module.
type Instance struct {
	Name string
	Def  module.Def
	// Table resolves style/options for any active-state set. Nil when Err
	// is set.
	Table *Table
	// On maps buttons/hover to actions: the shipped defaults' `on:`
	// overridden per-button by the entry's `on:` (a null entry binding
	// removes the button).
	On map[string][]module.Action
	// Priority orders this slot against the others when the bar runs out
	// of room: the lowest steps down its format ladder first. Default 0.
	Priority int
	// Items is the module's own spacing between its items (workspaces,
	// tray icons), over the entry's own colors. never inherited.
	Items Join
	// Join is set on a `join` entry: what goes at that one place, the
	// entry's keys over the enclosing container's.
	Join *Join
	// Groups lists ancestor group IDs enclosing this slot, outer to inner.
	Groups    []int
	GroupPads []module.Box
	// ID is the entry's id:, unique across the bar. Hot reload matches
	// entries with one by it, wherever they moved.
	ID     string
	idNode ast.Node
	// Entry tells the bar's entries apart by what they say. Every bar with
	// the same entry has the same one, which is how they share a plugin.
	Entry string
	// Hash identifies the entry's raw configuration; hot reload compares
	// it to decide keep/reconfigure/restart.
	Hash string
	// Err is set when this slot failed compilation; the runtime renders
	// an error chip in its place. The first issue is representative; all
	// are in Bar-level Issues too.
	Err *Issue
}

// Bar is a fully compiled configuration.
type Bar struct {
	Settings BarSettings
	// Menus is theme.menus for this output
	Menus  MenuTheme
	Left   []*Instance
	Middle []*Instance
	Right  []*Instance
	// Groups holds all compiled group containers in outer-to-inner DFS order.
	Groups []*Group
	// Join is the side spacing from bar.layout, its separator rendered over
	// theme.defaults. joins are layout, not modules; a different one at one
	// place is a `join` entry.
	Join Join
	// Vars are the theme's variables for this output, without the @
	Vars map[string]string
}

// GroupByID returns the compiled group with id, or nil.
func (b *Bar) GroupByID(id int) *Group {
	if id <= 0 || id > len(b.Groups) {
		return nil
	}
	g := b.Groups[id-1]
	if g != nil && g.ID == id {
		return g
	}
	for _, grp := range b.Groups {
		if grp.ID == id {
			return grp
		}
	}
	return nil
}

// Instances iterates all slots left to right.
func (b *Bar) Instances() []*Instance {
	out := make([]*Instance, 0, len(b.Left)+len(b.Middle)+len(b.Right))
	out = append(out, b.Left...)
	out = append(out, b.Middle...)
	out = append(out, b.Right...)
	return out
}

// Compile turns a parsed File into runtime instances. Issues accumulate
// across all entries; per-entry failures produce error-chip instances
// rather than dropping the slot.
func Compile(f *File) (*Bar, Issues) {
	var issues Issues
	theme := compileTheme(&f.Theme, &issues)
	barDefaults := f.Bar.Defaults == nil || *f.Bar.Defaults

	bar := &Bar{Settings: f.Bar, Menus: f.Theme.Menus, Join: f.Bar.Layout.Spacing.Resolve(theme.block, f.Theme.Vars), Vars: f.Theme.Vars}
	nextGroupID := 0
	sp := f.Bar.Layout.Spacing
	bar.Left = compileSide(f.Left, 0, "left", sp, theme, barDefaults, &nextGroupID, &bar.Groups, &issues)
	bar.Middle = compileSide(f.Middle, 1, "middle", sp, theme, barDefaults, &nextGroupID, &bar.Groups, &issues)
	bar.Right = compileSide(f.Right, 2, "right", sp, theme, barDefaults, &nextGroupID, &bar.Groups, &issues)
	checkIDs(bar, &issues)
	seen := map[string]int{}
	for _, inst := range bar.Instances() {
		k := inst.Entry
		inst.Entry = fmt.Sprintf("%s#%d", k, seen[k])
		seen[k]++
	}
	return bar, issues
}

// parseID reads an entry's or group's id:.
func parseID(n ast.Node, path string, issues *Issues) (string, ast.Node) {
	idn := yamlx.Sub(n, "id")
	if idn == nil {
		return "", nil
	}
	if !yamlx.IsString(idn) && !yamlx.IsInt(idn) || yamlx.Text(idn) == "" {
		issues.add(path+".id", idn, "id must be a non-empty name")
		return "", nil
	}
	return yamlx.Text(idn), idn
}

// checkIDs reports ids used twice across the bar. The later one in the
// file loses its id, so reload still matches the first.
func checkIDs(bar *Bar, issues *Issues) {
	type claim struct {
		id *string
		at ast.Node
	}
	var claims []claim
	for _, g := range bar.Groups {
		if g.Name != "" {
			claims = append(claims, claim{&g.Name, g.idNode})
		}
	}
	for _, inst := range bar.Instances() {
		if inst.ID != "" {
			claims = append(claims, claim{&inst.ID, inst.idNode})
		}
	}
	slices.SortFunc(claims, func(a, b claim) int {
		if d := yamlx.Line(a.at) - yamlx.Line(b.at); d != 0 {
			return d
		}
		return yamlx.Col(a.at) - yamlx.Col(b.at)
	})
	seen := map[string]bool{}
	for _, c := range claims {
		if seen[*c.id] {
			issues.add("id", c.at, "id %q is used more than once", *c.id)
			*c.id = ""
			continue
		}
		seen[*c.id] = true
	}
}

func compileSide(entries []ModuleEntry, sideIdx int, side string, sp Spacing, theme *compiledTheme, barDefaults bool, nextGroupID *int, groups *[]*Group, issues *Issues) []*Instance {
	out := make([]*Instance, 0, len(entries))
	scope := groupScope{side: sideIdx, spacing: sp}
	for i, e := range entries {
		path := fmt.Sprintf("%s[%d].%s", side, i, e.Name)
		if e.Name == "group" {
			compileGroup(e, path, scope, theme, barDefaults, nextGroupID, groups, &out, issues)
			continue
		}
		out = append(out, compileEntryInScope(e, path, scope, theme, barDefaults, issues))
	}
	return out
}

func compileEntryInScope(e ModuleEntry, path string, scope groupScope, theme *compiledTheme, barDefaults bool, issues *Issues) *Instance {
	h := entryHash(e)
	entry := h
	if scope.styleHash != "" {
		h = h + ":" + scope.styleHash
	}
	inst := &Instance{
		Name:      e.Name,
		Entry:     entry,
		Hash:      h,
		Groups:    slices.Clone(scope.ancestors),
		GroupPads: scope.groupPads,
	}
	if e.Name == "join" {
		before := len(*issues)
		inst.Def = joinDef
		j := decodeJoin(e.Node, path, issues).Over(scope.spacing).Resolve(scope.style.Over(theme.block), theme.vars)
		j.GapStyle = vaxis.Style{Background: scope.style.Style().Background}
		inst.Join = &j
		inst.Table = buildTable(joinDef, nil, nil, theme, scope.style, path, issues)
		if len(*issues) > before {
			inst.Err = &(*issues)[before]
		}
		return inst
	}

	def, ok := module.Lookup(e.Name)
	if !ok {
		before := len(*issues)
		hint := didYouMean(e.Name, module.Names())
		if r, gone := removedModules[e.Name]; gone {
			hint = r
		}
		issues.addHint(path, e.node(), hint, "unknown module %q", e.Name)
		inst.Err = &(*issues)[before]
		return inst
	}
	inst.Def = def
	if p := def.Plugin; p != nil {
		if p.Problem != "" {
			before := len(*issues)
			issues.add(path, e.node(), "plugin %q: %s", e.Name, p.Problem)
			inst.Err = &(*issues)[before]
			return inst
		}
		inst.Hash += ":" + p.Rev
	}

	before := len(*issues)
	inst.ID, inst.idNode = parseID(e.Node, path, issues)

	// The shipped-defaults layer can be dropped bar-wide or per entry.
	useDefaults := barDefaults
	if n := yamlx.Sub(e.Node, "defaults"); n != nil {
		if err := yamlx.Decode(n, &useDefaults); err != nil {
			issues.add(path+".defaults", n, "%s", yamlErr(err))
		}
	}
	var defs ast.Node
	if useDefaults {
		defs = defaultsNode(def)
	}

	// Priority cascade: shipped defaults < enclosing group < entry.
	if n := yamlx.Sub(defs, "priority"); n != nil {
		if err := yamlx.Decode(n, &inst.Priority); err != nil {
			issues.add(path+".priority", n, "%s", yamlErr(err))
		}
	}
	if scope.hasPriority {
		inst.Priority = scope.priority
	}
	if n := yamlx.Sub(e.Node, "priority"); n != nil {
		if err := yamlx.Decode(n, &inst.Priority); err != nil {
			issues.add(path+".priority", n, "%s", yamlErr(err))
		}
	}

	inst.Table = buildTable(def, e.Node, defs, theme, scope.style, path, issues)
	inst.Items = itemJoin(defs, e.Node, inst.Table, theme, path, issues)

	inst.On = make(map[string][]module.Action)
	if defs != nil {
		dpath := fmt.Sprintf("module %q defaults", def.Name)
		for btn, acts := range parseOn(yamlx.Sub(defs, "on"), dpath, issues) {
			if len(acts) > 0 {
				inst.On[btn] = acts
			}
		}
	}
	for btn, acts := range parseOn(yamlx.Sub(e.Node, "on"), path, issues) {
		if acts == nil { // explicit `button: ~` unbinds the default
			delete(inst.On, btn)
			continue
		}
		inst.On[btn] = acts
	}
	whens := map[string]bool{}
	for _, s := range inst.Table.States() {
		whens[s] = inst.Table.IsWhen(s)
	}
	validateActions(inst.On, def, inst.Table.States(), whens, path, e.node(), issues)

	if len(*issues) > before {
		inst.Err = &(*issues)[before]
	}
	return inst
}

// joinDef runs a `join` entry: a spacer slot that draws nothing itself,
// the layout draws its Join.
var joinDef = module.Def{
	Name:   "join",
	Doc:    "spacing at one place",
	New:    func() module.Instance { return module.Erase(&blankModule{}) },
	Spacer: true,
}

type blankModule struct{}

func (*blankModule) Init(*module.Ctx[module.None]) error { return nil }
func (*blankModule) Render(*module.Writer[module.None])  {}

// itemJoin compiles a module's own gap, separator and gap_hit, the entry's
// over the shipped ones. items never inherit the container's.
func itemJoin(defs, entry ast.Node, t *Table, theme *compiledTheme, path string, issues *Issues) Join {
	sp := decodeSpacing(entry, path, issues).Over(decodeSpacing(defs, path, issues))
	if t == nil {
		return Join{GapHit: DefaultGapHit}
	}
	if sp.Separator != nil {
		// the neighbors of a module's own separator are the module itself
		for _, p := range sp.Resolve(module.Block{}, theme.vars).Sep {
			if p.Style.Foreground == module.PrevColor || p.Style.Foreground == module.NextColor ||
				p.Style.Background == module.PrevColor || p.Style.Background == module.NextColor {
				issues.add(path+".separator", yamlx.Sub(entry, "separator"), "@prev and @next don't work in a module's own separator: its neighbors are the module itself")
				sp.Separator = nil
				break
			}
		}
	}
	base := t.ResolveBlock(nil)
	j := sp.Resolve(base, theme.vars)
	j.GapStyle = vaxis.Style{Background: base.Style().Background}
	return j
}

// node returns the best node to point issues at: the options node when the
// entry has one, else a positioned stub for bare-name entries.
func (e ModuleEntry) node() ast.Node {
	if e.Node != nil {
		return e.Node
	}
	return e.At
}

// MultiClickBindings names the entries and groups with double or triple
// click bindings.
func (b *Bar) MultiClickBindings() []string {
	var out []string
	has := func(on map[string][]module.Action) bool {
		for _, k := range module.MultiClicks {
			if len(on[k]) > 0 {
				return true
			}
		}
		return false
	}
	for _, side := range [][]*Instance{b.Left, b.Middle, b.Right} {
		for _, in := range side {
			if in != nil && has(in.On) {
				out = append(out, in.Name)
			}
		}
	}
	for _, g := range b.Groups {
		if g != nil && has(g.On) {
			name := g.Name
			if name == "" {
				name = fmt.Sprintf("group %d", g.ID)
			}
			out = append(out, name)
		}
	}
	return out
}
