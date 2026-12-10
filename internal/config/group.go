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

	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
	"gopkg.in/yaml.v3"
)

const DefaultDrawerHideDelay = 400 * time.Millisecond

// DrawerConfig controls collapsible drawer behavior on a group.
type DrawerConfig struct {
	Enabled   bool
	Reveal    string        // "hover" (default) or "click"
	Leader    string        // "first" (default) or "last"
	HideDelay time.Duration // default 400ms
}

func (d *DrawerConfig) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			d.Enabled = false
			return nil
		}
		if n.Tag == "!!bool" {
			d.Enabled = n.Value == "true"
			if d.Enabled {
				d.fillDefaults()
			}
			return nil
		}
		if n.Tag == "!!str" {
			switch n.Value {
			case "hover", "click":
				d.Enabled = true
				d.Reveal = n.Value
				d.fillDefaults()
				return nil
			case "none", "false", "":
				d.Enabled = false
				return nil
			default:
				return fmt.Errorf(`invalid drawer reveal %q, valid options are: ["hover", "click"]`, n.Value)
			}
		}
		return fmt.Errorf("drawer must be a bool, reveal mode, or mapping")
	case yaml.MappingNode:
		var raw struct {
			Reveal    string         `yaml:"reveal"`
			Leader    string         `yaml:"leader"`
			HideDelay *time.Duration `yaml:"hide_delay"`
		}
		if err := n.Decode(&raw); err != nil {
			return err
		}
		d.Enabled = true
		d.Reveal = raw.Reveal
		d.Leader = raw.Leader
		if raw.HideDelay != nil {
			d.HideDelay = *raw.HideDelay
		} else {
			d.HideDelay = DefaultDrawerHideDelay
		}
		d.fillDefaults()
		return nil
	default:
		return fmt.Errorf("drawer must be a bool, reveal mode, or mapping")
	}
}

func (d *DrawerConfig) fillDefaults() {
	if d.Reveal == "" {
		d.Reveal = "hover"
	}
	if d.Leader == "" {
		d.Leader = "first"
	}
	if d.HideDelay == 0 {
		d.HideDelay = DefaultDrawerHideDelay
	}
}

func (d *DrawerConfig) validate(n *yaml.Node, path string, issues *Issues) {
	if n != nil && n.Kind == yaml.MappingNode {
		checkKeys(n, path, []string{"reveal", "leader", "hide_delay"}, issues)
	}
	if !d.Enabled {
		return
	}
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
			"cannot be negative, got %v", d.HideDelay)
	}
}

// Group is one compiled visual/layout container wrapping a contiguous range of
// leaf module slots on one side of the bar.
type Group struct {
	ID       int    // unique 1-based id within the bar
	Name     string // optional user id:
	Side     int    // 0 left, 1 middle, 2 right
	Parent   int    // 0 if top-level, else enclosing Group.ID
	Depth    int
	Gap      string
	HasGap   bool
	GapStyle vaxis.Style
	Padding  module.Padding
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
	"id", "modules", "gap", "padding",
	"fg", "bg", "bold", "dim", "italic", "underline", "blink", "reverse", "strikethrough",
	"cursor", "effects", "tooltip", "text_size", "valign", "font", "priority", "on", "drawer",
}

// groupStyleOnly keeps only visual/cursor fields that cascade to child modules.
func groupStyleOnly(b module.Block) module.Block {
	return module.Block{
		Fg:            b.Fg,
		Bg:            b.Bg,
		Bold:          b.Bold,
		Dim:           b.Dim,
		Italic:        b.Italic,
		Underline:     b.Underline,
		Blink:         b.Blink,
		Reverse:       b.Reverse,
		Strikethrough: b.Strikethrough,
		Cursor:        b.Cursor,
		TextSize:      b.TextSize,
		VAlign:        b.VAlign,
		Font:          b.Font,
	}
}

type groupScope struct {
	side        int
	parentID    int
	depth       int
	ancestors   []int
	style       module.Block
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

func validateGroupActions(on map[string][]module.Action, hasDrawer bool, path string, n *yaml.Node, issues *Issues) {
	for btn, acts := range on {
		p := path + ".on." + btn
		for _, a := range acts {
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
	if n == nil || n.Kind != yaml.MappingNode {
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

	if idn := subNode(n, "id"); idn != nil && !isNull(idn) {
		if err := idn.Decode(&g.Name); err != nil {
			issues.add(path+".id", idn, "%s", yamlErr(err))
		}
	}
	if gn := subNode(n, "gap"); gn != nil {
		g.HasGap = true
		if !isNull(gn) {
			if err := gn.Decode(&g.Gap); err != nil {
				issues.add(path+".gap", gn, "%s", yamlErr(err))
			}
		}
	}

	childHasPri := scope.hasPriority
	childPri := scope.priority
	if pn := subNode(n, "priority"); pn != nil && !isNull(pn) {
		if err := pn.Decode(&g.Priority); err != nil {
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
	}

	ownStyle := groupStyleOnly(blk)
	inheritedStyle := ownStyle.Over(scope.style)
	resolvedStyle := inheritedStyle.Over(theme.block)
	g.Style = resolvedStyle.Style()
	g.GapStyle = g.Style
	g.Cursor = resolvedStyle.Shape()

	if dn := subNode(n, "drawer"); dn != nil && !isNull(dn) {
		var dc DrawerConfig
		if err := dn.Decode(&dc); err != nil {
			issues.add(path+".drawer", dn, "%s", yamlErr(err))
		} else {
			dc.validate(dn, path+".drawer", issues)
			if dc.Enabled {
				g.Drawer = &dc
			}
		}
	}

	if onNode := subNode(n, "on"); onNode != nil && !isNull(onNode) {
		g.On = parseOn(onNode, path+".on", issues)
		validateGroupActions(g.On, g.Drawer != nil, path, onNode, issues)
	}

	*groups = append(*groups, g)

	modNode := subNode(n, "modules")
	if isNull(modNode) {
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
		style:       inheritedStyle,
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
