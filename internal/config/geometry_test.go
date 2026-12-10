// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"testing"

	"github.com/nekorg/katnip"
)

func TestBarGeometryAndSurfaceParsing(t *testing.T) {
	yaml := `
theme:
  vars:
    bg_main: "#1e1e2e"
    bg_trans: "#1e1e2ecc"
    accent: "#cba6f7"
bar:
  edge: bottom
  margin:
    top: 4
    bottom: 8
    left: 16
    right: 16
  height: 36px
  exclusive_zone: none
  bg: "@bg_trans"
  menus:
    opacity: 0.92
    bg: "@bg_main"
    fg: "#cdd6f4"
    hover_bg: "@accent"
    hover_fg: "#11111b"
    padding:
      x: 2
      y: 1
    effects:
      glow:
        tint: "@accent"
`
	f, issues := Load([]byte(yaml), "test.yaml")
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
	if f.Bar.Edge != "bottom" || f.Bar.KatnipEdge() != katnip.EdgeBottom {
		t.Fatalf("edge = %q (%v)", f.Bar.Edge, f.Bar.KatnipEdge())
	}
	wantMargin := MarginSettings{Top: 4, Bottom: 8, Left: 16, Right: 16}
	if f.Bar.Margin != wantMargin {
		t.Fatalf("margin = %+v, want %+v", f.Bar.Margin, wantMargin)
	}
	if !f.Bar.Height.Px || f.Bar.Height.Value != 36 {
		t.Fatalf("height = %+v, want 36px", f.Bar.Height)
	}
	if f.Bar.ExclusiveZone.Auto || f.Bar.ExclusiveZone.Value != 0 {
		t.Fatalf("exclusive_zone = %+v, want none (0)", f.Bar.ExclusiveZone)
	}
	rgb, hasRGB, opacity := f.Bar.ResolvedSurface(false)
	if !hasRGB || rgb != 0x1e1e2e {
		t.Fatalf("surface rgb = %#x (has=%v), want 0x1e1e2e", rgb, hasRGB)
	}
	if opacity < 0.79 || opacity > 0.81 {
		t.Fatalf("surface opacity = %v, want ~0.8", opacity)
	}
	if _, _, opacity := f.Bar.ResolvedSurface(true); opacity != 0 {
		t.Fatalf("shader backdrop opacity = %v, want 0", opacity)
	}
	if f.Bar.Menus.Opacity == nil || *f.Bar.Menus.Opacity != 0.92 {
		t.Fatalf("menus.opacity = %v, want 0.92", f.Bar.Menus.Opacity)
	}
	if f.Bar.Menus.Bg != "#1e1e2e" || f.Bar.Menus.HoverBg != "#cba6f7" {
		t.Fatalf("menus colors not expanded: bg=%q hover_bg=%q", f.Bar.Menus.Bg, f.Bar.Menus.HoverBg)
	}
	if f.Bar.Menus.Padding.X != 2 || f.Bar.Menus.Padding.Y != 1 {
		t.Fatalf("menus padding = %+v, want {2, 1}", f.Bar.Menus.Padding)
	}
	if f.Bar.Menus.Effects == nil || len(f.Bar.Menus.Effects.Order) != 1 || f.Bar.Menus.Effects.Order[0] != "glow" {
		t.Fatalf("menus effects = %+v", f.Bar.Menus.Effects)
	}
}

func TestBarGeometryShorthandsAndTransparent(t *testing.T) {
	yaml := `
bar:
  margin: 12
  height: 2
  exclusive_zone: 40
  bg: transparent
  menus:
    padding: 2
`
	f, issues := Load([]byte(yaml), "test.yaml")
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
	if f.Bar.Margin != (MarginSettings{Top: 12, Bottom: 12, Left: 12, Right: 12}) {
		t.Fatalf("scalar margin = %+v", f.Bar.Margin)
	}
	if f.Bar.Height.Px || f.Bar.Height.Value != 2 {
		t.Fatalf("cell height = %+v", f.Bar.Height)
	}
	if f.Bar.ExclusiveZone.Auto || f.Bar.ExclusiveZone.Value != 40 {
		t.Fatalf("exclusive_zone = %+v", f.Bar.ExclusiveZone)
	}
	_, hasRGB, op := f.Bar.ResolvedSurface(false)
	if hasRGB || op != 0 {
		t.Fatalf("transparent bg: hasRGB=%v op=%v", hasRGB, op)
	}
	if f.Bar.Menus.Padding.X != 2 || f.Bar.Menus.Padding.Y != 2 {
		t.Fatalf("scalar menu padding = %+v", f.Bar.Menus.Padding)
	}
}

func TestBarGeometryValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"bad edge", "bar:\n  edge: diagonal\n"},
		{"negative margin", "bar:\n  margin: -4\n"},
		{"zero height", "bar:\n  height: 0px\n"},
		{"bad opacity", "bar:\n  opacity: 1.5\n"},
		{"bad bg", "bar:\n  bg: notacolor\n"},
		{"bad menu opacity", "bar:\n  menus:\n    opacity: -0.1\n"},
		{"bad menu color", "bar:\n  menus:\n    hover_bg: nope\n"},
		{"bad menu key", "bar:\n  menus:\n    bogus: 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Load([]byte(tc.yaml), "test.yaml")
			if len(issues) == 0 {
				t.Fatalf("expected validation issue for %s", tc.name)
			}
		})
	}
}

func TestOutputOverrideGeometryAndSurface(t *testing.T) {
	yaml := `
bar:
  outputs: all
  edge: top
  height: 32px
  margin: 8
outputs:
  HDMI-A-1:
    bar:
      edge: bottom
      height: 44px
      margin:
        bottom: 12
      opacity: 0.85
`
	f, issues := Load([]byte(yaml), "test.yaml")
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
	ov := f.For("HDMI-A-1")
	if ov.Bar.Edge != "bottom" {
		t.Fatalf("override edge = %q, want bottom", ov.Bar.Edge)
	}
	if !ov.Bar.Height.Px || ov.Bar.Height.Value != 44 {
		t.Fatalf("override height = %+v, want 44px", ov.Bar.Height)
	}
	if ov.Bar.Margin != (MarginSettings{Bottom: 12}) {
		t.Fatalf("override margin = %+v", ov.Bar.Margin)
	}
	if ov.Bar.Opacity == nil || *ov.Bar.Opacity != 0.85 {
		t.Fatalf("override opacity = %v, want 0.85", ov.Bar.Opacity)
	}
}
