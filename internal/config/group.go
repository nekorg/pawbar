// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
	"go.rockorager.dev/vaxis"
)

const DefaultDrawerHideDelay = 400 * time.Millisecond

// DrawerConfig controls collapsible drawer behavior on a group. In yaml
// it is a Toggle whose shorthand is the reveal mode: `drawer: click`.
type DrawerConfig struct {
	Reveal    string          `yaml:"reveal"`     // "hover" (default) or "click"
	Leader    string          `yaml:"leader"`     // "first" (default) or "last"
	HideDelay module.Duration `yaml:"hide_delay"` // default 400ms
}

func (d *DrawerConfig) setShorthand(s string) error {
	switch s {
	case "hover", "click":
		d.Reveal = s
		return nil
	}
	return fmt.Errorf(`invalid drawer reveal %q, valid options are: ["hover", "click"]`, s)
}

func newDrawer() Toggle[DrawerConfig] {
	return Toggle[DrawerConfig]{Val: DrawerConfig{
		Reveal:    "hover",
		Leader:    "first",
		HideDelay: module.Duration(DefaultDrawerHideDelay),
	}}
}

func (d *DrawerConfig) validate(n ast.Node, path string, issues *Issues) {
	switch d.Reveal {
	case "hover", "click":
	default:
		issues.add(path+".reveal", subNodeOr(n, "reveal", n),
			`invalid reveal %q, valid options are: ["hover", "click"]`, d.Reveal)
	}
	switch d.Leader {
	case "first", "last":
	default:
		issues.add(path+".leader", subNodeOr(n, "leader", n),
			`invalid leader %q, valid options are: ["first", "last"]`, d.Leader)
	}
	if d.HideDelay < 0 {
		issues.add(path+".hide_delay", subNodeOr(n, "hide_delay", n),
			"cannot be negative, got %v", d.HideDelay.Go())
	}
}

// Group is one compiled visual/layout container wrapping a contiguous range of
// leaf module slots on one side of the bar.
type Group struct {
	ID     int    // unique 1-based id within the bar
	Name   string // optional user id:
	idNode ast.Node
	Side   int // 0 left, 1 middle, 2 right
	Parent int // 0 if top-level, else enclosing Group.ID
	Depth  int
	// Spacing is the group's gap, separator and gap_hit over its parent's;
	// Join is it rendered in the group's style.
	Spacing  Spacing
	Join     Join
	Padding  module.Box
	Style    vaxis.Style
	Cursor   vaxis.MouseShape
	Effects  *module.Effects
	Tooltip  *module.TooltipSpec
	On       map[string][]module.Action
	Priority int
	Drawer   *DrawerConfig

	// contiguous leaf slot range [FirstSlot, LastSlot) on Side
	FirstSlot int
	LastSlot  int
	// contiguous leaf slot range of the drawer's leader child when Drawer != nil
	LeaderFirst int
	LeaderLast  int
}

var groupAllowedKeys = []string{
	"id", "modules", "gap", "separator", "gap_hit", "padding",
	"fg", "bg", "bold", "dim", "italic", "underline", "blink", "reverse", "strikethrough",
	"cursor", "effects", "tooltip", "text_size", "valign", "font", "priority", "on", "drawer",
}

// groupStyleOnly keeps only visual/cursor fields that cascade to child modules.
func groupStyleOnly(b module.Block) module.Block {
	b.Padding, b.Format, b.Effects, b.Tooltip, b.Maps = nil, nil, nil, nil, nil
	return b.Settled("padding", "format")
}

type groupScope struct {
	side        int
	parentID    int
	depth       int
	ancestors   []int
	groupPads   []module.Box
	style       module.Block
	spacing     Spacing
	priority    int
	hasPriority bool
	styleHash   string
}

func (s groupScope) childHash(extra string) string {
	if s.styleHash == "" && extra == "" {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(s.styleHash))
	h.Write([]byte{0})
	h.Write([]byte(extra))
	return hex.EncodeToString(h.Sum(nil))
}

func validateGroupActions(on map[string][]module.Action, hasDrawer bool, path string, n ast.Node, issues *Issues) {
	for btn, acts := range on {
		p := path + ".on." + btn
		for _, a := range acts {
			if btn == "hover" && a.Delay != nil {
				issues.add(p, n, "group hover bindings don't take a delay")
			}
			if a.Align != (menu.Align{}) {
				issues.add(p, n, "groups open no menus, only a module's binding takes an align")
			}
			switch {
			case a.Verb != "":
				if a.Verb == "toggle-drawer" && hasDrawer {
					continue
				}
				issues.add(p, n, "group does not support verb %q", a.Verb)
			case a.Set != "":
				issues.add(p, n, "group does not support state toggle %q", a.Set)
			case len(a.Cycle) > 0:
				issues.add(p, n, "group does not support state cycle")
			}
		}
	}
}

func compileGroup(
	e ModuleEntry,
	path string,
	scope groupScope,
	theme *compiledTheme,
	barDefaults bool,
	nextGroupID *int,
	groups *[]*Group,
	out *[]*Instance,
	issues *Issues,
) {
	n := e.Node
	if n == nil || !yamlx.IsMap(n) {
		issues.add(path, e.node(), "group must be a mapping with `modules:`")
		return
	}
	checkKeys(n, path, groupAllowedKeys, issues)

	*nextGroupID++
	gid := *nextGroupID
	g := &Group{
		ID:        gid,
		Side:      scope.side,
		Parent:    scope.parentID,
		Depth:     scope.depth,
		Priority:  scope.priority,
		FirstSlot: len(*out),
	}

	g.Name, g.idNode = parseID(n, path, issues)
	g.Spacing = decodeSpacing(n, path, issues).Over(scope.spacing)

	childHasPri := scope.hasPriority
	childPri := scope.priority
	if pn := yamlx.Sub(n, "priority"); pn != nil && !yamlx.IsNull(pn) {
		if err := yamlx.Decode(pn, &g.Priority); err != nil {
			issues.add(path+".priority", pn, "%s", yamlErr(err))
		} else {
			childHasPri = true
			childPri = g.Priority
		}
	}

	blk := decodeBlock(n, path, issues)
	g.Padding = blk.Pad()
	g.Effects = blk.Effects
	if blk.Tooltip != nil && !blk.Tooltip.Clear {
		g.Tooltip = blk.Tooltip
		if f := blk.Tooltip.Format; f != nil {
			checkTagColors(path+".tooltip", n, theme.vars, issues, f)
			for _, name := range f.Placeholders() {
				issues.add(path+".tooltip", n, "a group has no placeholders, %q can't be used in its tooltip", name)
			}
		}
	}

	ownStyle := groupStyleOnly(blk)
	inheritedStyle := ownStyle.Over(scope.style)
	resolvedStyle := inheritedStyle.Over(theme.block)
	g.Style = resolvedStyle.Style()
	g.Join = g.Spacing.Resolve(resolvedStyle, theme.vars)
	g.Join.GapStyle = vaxis.Style{Background: inheritedStyle.Style().Background}
	g.Cursor = resolvedStyle.Shape()

	if dn := yamlx.Sub(n, "drawer"); dn != nil {
		dc := newDrawer()
		before := len(*issues)
		dc.decodeNode(dn, path+".drawer", issues)
		if len(*issues) == before && dc.On {
			dc.Val.validate(dn, path+".drawer", issues)
			g.Drawer = &dc.Val
		}
	}

	if onNode := yamlx.Sub(n, "on"); onNode != nil && !yamlx.IsNull(onNode) {
		g.On = parseOn(onNode, path+".on", issues)
		validateGroupActions(g.On, g.Drawer != nil, path, onNode, issues)
	}

	*groups = append(*groups, g)

	modNode := yamlx.Sub(n, "modules")
	if yamlx.IsNull(modNode) {
		g.LastSlot = len(*out)
		return
	}
	children := parseEntries(modNode, path+".modules", issues)

	// hash only fields that alter compiled child instances (style + priority)
	var styleTag string
	if !ownStyle.IsZero() || childHasPri {
		styleTag = fmt.Sprintf("g:%d:%v:%d", gid, g.Style, childPri)
	}
	childScope := groupScope{
		side:        scope.side,
		parentID:    gid,
		depth:       scope.depth + 1,
		ancestors:   append(slices.Clone(scope.ancestors), gid),
		groupPads:   append(slices.Clip(scope.groupPads), g.Padding),
		style:       inheritedStyle,
		spacing:     g.Spacing,
		priority:    childPri,
		hasPriority: childHasPri,
		styleHash:   scope.childHash(styleTag),
	}

	type childSpan struct{ first, last int }
	spans := make([]childSpan, 0, len(children))
	for i, ce := range children {
		cpath := fmt.Sprintf("%s.modules[%d].%s", path, i, ce.Name)
		s0 := len(*out)
		if ce.Name == "group" {
			compileGroup(ce, cpath, childScope, theme, barDefaults, nextGroupID, groups, out, issues)
		} else {
			*out = append(*out, compileEntryInScope(ce, cpath, childScope, theme, barDefaults, issues))
		}
		spans = append(spans, childSpan{first: s0, last: len(*out)})
	}
	g.LastSlot = len(*out)

	if g.Drawer != nil && len(spans) > 0 {
		leader := spans[0]
		if g.Drawer.Leader == "last" {
			leader = spans[len(spans)-1]
		}
		g.LeaderFirst = leader.first
		g.LeaderLast = leader.last
	}
}
