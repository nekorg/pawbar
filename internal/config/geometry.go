// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/lookup/colors"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// MarginSettings sets layer-shell outer margins in logical pixels.
type MarginSettings struct {
	Top    int `yaml:"top"`
	Bottom int `yaml:"bottom"`
	Left   int `yaml:"left"`
	Right  int `yaml:"right"`
}

func (m *MarginSettings) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) {
			*m = MarginSettings{}
			return nil
		}
		var v int
		if err := yamlx.Decode(n, &v); err != nil {
			return errors.New("margin must be an integer or {top, bottom, left, right} mapping")
		}
		*m = MarginSettings{Top: v, Bottom: v, Left: v, Right: v}
		return nil
	case yamlx.Map:
		type raw MarginSettings
		var r raw
		for key := range yamlx.Pairs(n) {
			k := yamlx.KeyText(key)
			if k != "top" && k != "bottom" && k != "left" && k != "right" {
				return fmt.Errorf("unknown margin key %q (valid: top, bottom, left, right)", k)
			}
		}
		if err := yamlx.Decode(n, &r); err != nil {
			return err
		}
		*m = MarginSettings(r)
		return nil
	default:
		return errors.New("margin must be an integer or {top, bottom, left, right} mapping")
	}
}

func (m MarginSettings) validate(n ast.Node, issues *Issues) {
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

func (s *SizeSpec) UnmarshalYAML(n ast.Node) error {
	if !yamlx.IsScalar(n) {
		return errors.New("height must be an integer (cells) or pixel string like \"36px\"")
	}
	if yamlx.IsNull(n) {
		*s = SizeSpec{}
		return nil
	}
	s.set = true
	if yamlx.IsInt(n) {
		var v int
		if err := yamlx.Decode(n, &v); err != nil {
			return err
		}
		s.Value, s.Px = v, false
		return nil
	}
	raw := strings.TrimSpace(yamlx.Text(n))
	px := false
	if strings.HasSuffix(raw, "px") {
		px = true
		raw = strings.TrimSpace(strings.TrimSuffix(raw, "px"))
	} else if strings.HasSuffix(raw, "c") {
		raw = strings.TrimSpace(strings.TrimSuffix(raw, "c"))
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("invalid height %q", yamlx.Text(n))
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

func (s SizeSpec) validate(n ast.Node, issues *Issues) {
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

func (e *ExclusiveZoneSpec) UnmarshalYAML(n ast.Node) error {
	if !yamlx.IsScalar(n) {
		return errors.New("exclusive_zone must be \"auto\", \"none\", or an integer")
	}
	if yamlx.IsNull(n) {
		*e = ExclusiveZoneSpec{Auto: true}
		return nil
	}
	e.set = true
	if yamlx.IsInt(n) {
		var v int
		if err := yamlx.Decode(n, &v); err != nil {
			return err
		}
		e.Auto, e.Value = false, v
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(yamlx.Text(n))) {
	case "auto", "":
		e.Auto, e.Value = true, 0
		return nil
	case "none":
		e.Auto, e.Value = false, 0
		return nil
	default:
		v, err := strconv.Atoi(strings.TrimSpace(yamlx.Text(n)))
		if err != nil {
			return fmt.Errorf("invalid exclusive_zone %q (valid: auto, none, or integer)", yamlx.Text(n))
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

func (p *MenuPadding) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) {
			*p = MenuPadding{}
			return nil
		}
		var v int
		if err := yamlx.Decode(n, &v); err != nil {
			return errors.New("menu padding must be an integer, [x, y] list, or {x, y} mapping")
		}
		*p = MenuPadding{X: v, Y: v}
		return nil
	case yamlx.Seq:
		if yamlx.Len(n) < 1 || yamlx.Len(n) > 2 {
			return fmt.Errorf("menu padding list must have 1 or 2 entries, got %d", yamlx.Len(n))
		}
		var x int
		if err := yamlx.Decode(yamlx.Items(n)[0], &x); err != nil {
			return err
		}
		y := x
		if yamlx.Len(n) == 2 {
			if err := yamlx.Decode(yamlx.Items(n)[1], &y); err != nil {
				return err
			}
		}
		*p = MenuPadding{X: x, Y: y}
		return nil
	case yamlx.Map:
		for key := range yamlx.Pairs(n) {
			k := yamlx.KeyText(key)
			if k != "x" && k != "y" {
				return fmt.Errorf("unknown menu padding key %q (valid: x, y)", k)
			}
		}
		type raw MenuPadding
		var r raw
		if err := yamlx.Decode(n, &r); err != nil {
			return err
		}
		*p = MenuPadding(r)
		return nil
	default:
		return errors.New("menu padding must be an integer, [x, y] list, or {x, y} mapping")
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

// KatnipEdge maps layout.edge to a katnip.Edge.
func (b BarSettings) KatnipEdge() katnip.Edge {
	switch b.Layout.Edge {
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
// inherited is the opacity an unset bar.opacity falls back to.
func (b BarSettings) ResolvedSurface(backdrop bool, inherited float64) (bgRGB uint32, hasBg bool, opacity float64) {
	opacity = inherited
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
