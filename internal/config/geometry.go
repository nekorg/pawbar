// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/lookup/colors"
	"gopkg.in/yaml.v3"
)

// MarginSettings sets layer-shell outer margins in logical pixels.
type MarginSettings struct {
	Top    int `yaml:"top"`
	Bottom int `yaml:"bottom"`
	Left   int `yaml:"left"`
	Right  int `yaml:"right"`
}

func (m MarginSettings) Katnip() katnip.Margins {
	return katnip.Margins{Top: m.Top, Bottom: m.Bottom, Left: m.Left, Right: m.Right}
}

func (m *MarginSettings) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			*m = MarginSettings{}
			return nil
		}
		var v int
		if err := n.Decode(&v); err != nil {
			return &yaml.TypeError{Errors: []string{"margin must be an integer or {top, bottom, left, right} mapping"}}
		}
		*m = MarginSettings{Top: v, Bottom: v, Left: v, Right: v}
		return nil
	case yaml.MappingNode:
		type raw MarginSettings
		var r raw
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if k != "top" && k != "bottom" && k != "left" && k != "right" {
				return fmt.Errorf("unknown margin key %q (valid: top, bottom, left, right)", k)
			}
		}
		if err := n.Decode(&r); err != nil {
			return err
		}
		*m = MarginSettings(r)
		return nil
	default:
		return &yaml.TypeError{Errors: []string{"margin must be an integer or {top, bottom, left, right} mapping"}}
	}
}

func (m MarginSettings) validate(n *yaml.Node, issues *Issues) {
	if m.Top < 0 {
		issues.add("bar.margin.top", n, "cannot be negative, got %d", m.Top)
	}
	if m.Bottom < 0 {
		issues.add("bar.margin.bottom", n, "cannot be negative, got %d", m.Bottom)
	}
	if m.Left < 0 {
		issues.add("bar.margin.left", n, "cannot be negative, got %d", m.Left)
	}
	if m.Right < 0 {
		issues.add("bar.margin.right", n, "cannot be negative, got %d", m.Right)
	}
}

// SizeSpec is a bar thickness in terminal cells or logical pixels ("36px").
type SizeSpec struct {
	Value int
	Px    bool
	set   bool
}

func (s SizeSpec) IsSet() bool { return s.set }

func (s SizeSpec) Equal(o SizeSpec) bool { return s.Value == o.Value && s.Px == o.Px }

func (s *SizeSpec) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return &yaml.TypeError{Errors: []string{"height must be an integer (cells) or pixel string like \"36px\""}}
	}
	if n.Tag == "!!null" {
		*s = SizeSpec{}
		return nil
	}
	s.set = true
	if n.Tag == "!!int" {
		var v int
		if err := n.Decode(&v); err != nil {
			return err
		}
		s.Value, s.Px = v, false
		return nil
	}
	raw := strings.TrimSpace(n.Value)
	px := false
	if strings.HasSuffix(raw, "px") {
		px = true
		raw = strings.TrimSpace(strings.TrimSuffix(raw, "px"))
	} else if strings.HasSuffix(raw, "c") {
		raw = strings.TrimSpace(strings.TrimSuffix(raw, "c"))
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("invalid height %q", n.Value)
	}
	s.Value, s.Px = v, px
	return nil
}

func (s *SizeSpec) fillDefaults() {
	if !s.set {
		s.Value = 1
		s.Px = false
	}
}

func (s SizeSpec) validate(n *yaml.Node, issues *Issues) {
	if s.Value < 1 {
		issues.add("bar.height", n, "must be at least 1, got %d", s.Value)
	}
}

// ExclusiveZoneSpec controls Wayland layer-shell exclusive zone reservation.
type ExclusiveZoneSpec struct {
	Auto  bool
	Value int
	set   bool
}

func (e ExclusiveZoneSpec) Equal(o ExclusiveZoneSpec) bool {
	return e.Auto == o.Auto && (e.Auto || e.Value == o.Value)
}

func (e *ExclusiveZoneSpec) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return &yaml.TypeError{Errors: []string{"exclusive_zone must be \"auto\", \"none\", or an integer"}}
	}
	if n.Tag == "!!null" {
		*e = ExclusiveZoneSpec{Auto: true}
		return nil
	}
	e.set = true
	if n.Tag == "!!int" {
		var v int
		if err := n.Decode(&v); err != nil {
			return err
		}
		e.Auto, e.Value = false, v
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(n.Value)) {
	case "auto", "":
		e.Auto, e.Value = true, 0
		return nil
	case "none":
		e.Auto, e.Value = false, 0
		return nil
	default:
		v, err := strconv.Atoi(strings.TrimSpace(n.Value))
		if err != nil {
			return fmt.Errorf("invalid exclusive_zone %q (valid: auto, none, or integer)", n.Value)
		}
		e.Auto, e.Value = false, v
		return nil
	}
}

func (e *ExclusiveZoneSpec) fillDefaults() {
	if !e.set {
		e.Auto = true
	}
}

// MenuPadding is horizontal/vertical cell padding inside popup menus.
type MenuPadding struct {
	X int `yaml:"x"`
	Y int `yaml:"y"`
}

func (p *MenuPadding) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			*p = MenuPadding{}
			return nil
		}
		var v int
		if err := n.Decode(&v); err != nil {
			return &yaml.TypeError{Errors: []string{"menu padding must be an integer, [x, y] list, or {x, y} mapping"}}
		}
		*p = MenuPadding{X: v, Y: v}
		return nil
	case yaml.SequenceNode:
		if len(n.Content) < 1 || len(n.Content) > 2 {
			return fmt.Errorf("menu padding list must have 1 or 2 entries, got %d", len(n.Content))
		}
		var x int
		if err := n.Content[0].Decode(&x); err != nil {
			return err
		}
		y := x
		if len(n.Content) == 2 {
			if err := n.Content[1].Decode(&y); err != nil {
				return err
			}
		}
		*p = MenuPadding{X: x, Y: y}
		return nil
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if k != "x" && k != "y" {
				return fmt.Errorf("unknown menu padding key %q (valid: x, y)", k)
			}
		}
		type raw MenuPadding
		var r raw
		if err := n.Decode(&r); err != nil {
			return err
		}
		*p = MenuPadding(r)
		return nil
	default:
		return &yaml.TypeError{Errors: []string{"menu padding must be an integer, [x, y] list, or {x, y} mapping"}}
	}
}

// SurfaceColor is a parsed RGB + optional alpha surface color.
type SurfaceColor struct {
	RGB         uint32
	Alpha       float64
	HasRGB      bool
	HasAlpha    bool
	Transparent bool
}

// ParseSurfaceColor parses "transparent", "#rrggbbaa", "#rrggbb", "#rgb",
// "rgb(r,g,b)", or named colors into a 24-bit RGB int + alpha.
func ParseSurfaceColor(s string) (SurfaceColor, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return SurfaceColor{}, nil
	}
	if strings.EqualFold(s, "transparent") {
		return SurfaceColor{Alpha: 0, HasAlpha: true, Transparent: true}, nil
	}
	if strings.HasPrefix(s, "#") && len(s) == 9 {
		n, err := strconv.ParseUint(s[1:], 16, 32)
		if err != nil {
			return SurfaceColor{}, fmt.Errorf("bad hex color %q: %w", s, err)
		}
		rgb := uint32(n >> 8)
		a := float64(n&0xff) / 255.0
		return SurfaceColor{
			RGB:         rgb,
			Alpha:       a,
			HasRGB:      true,
			HasAlpha:    true,
			Transparent: a == 0,
		}, nil
	}
	c, err := colors.ParseColor(s)
	if err != nil {
		return SurfaceColor{}, err
	}
	p := c.Params()
	if len(p) != 3 {
		return SurfaceColor{}, fmt.Errorf("surface color %q must resolve to an RGB color", s)
	}
	rgb := uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
	return SurfaceColor{RGB: rgb, Alpha: 1, HasRGB: true}, nil
}

// KatnipEdge maps BarSettings.Edge to a katnip.Edge.
func (b BarSettings) KatnipEdge() katnip.Edge {
	switch b.Edge {
	case "bottom":
		return katnip.EdgeBottom
	case "left":
		return katnip.EdgeLeft
	case "right":
		return katnip.EdgeRight
	default:
		return katnip.EdgeTop
	}
}

// ResolvedSurface computes kitty background RGB and opacity for the bar window.
func (b BarSettings) ResolvedSurface(backdrop bool) (bgRGB uint32, hasBg bool, opacity float64) {
	opacity = 1.0
	if b.Opacity != nil {
		opacity = *b.Opacity
	}
	sc, err := ParseSurfaceColor(b.Bg)
	if err != nil {
		return 0, false, opacity
	}
	if sc.Transparent {
		return 0, false, 0.0
	}
	if sc.HasRGB {
		bgRGB, hasBg = sc.RGB, true
	}
	if sc.HasAlpha && sc.Alpha < 1.0 {
		if backdrop {
			// shaders composite per-pixel alpha when bg has transparency
			return bgRGB, hasBg, 0.0
		}
		opacity *= sc.Alpha
	}
	return bgRGB, hasBg, opacity
}
