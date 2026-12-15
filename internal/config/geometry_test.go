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
  menus:
    opacity: 0.92
    bg: "@bg_main"
    fg: "#cdd6f4"
    padding:
      x: 2
      y: 1
    effects:
      glow:
        tint: "@accent"
    states:
      hover: {bg: "@accent", fg: "#11111b", bold: true}
bar:
  layout:
    edge: bottom
    margin:
      top: 4
      bottom: 8
      left: 16
      right: 16
    height: 36px
    exclusive_zone: none
  bg: "@bg_trans"
`
	f, issues := Load([]byte(yaml), "test.yaml")
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
	if f.Bar.Layout.Edge != "bottom" || f.Bar.KatnipEdge() != katnip.EdgeBottom {
		t.Fatalf("edge = %q (%v)", f.Bar.Layout.Edge, f.Bar.KatnipEdge())
	}
	wantMargin := MarginSettings{Top: 4, Bottom: 8, Left: 16, Right: 16}
	if f.Bar.Layout.Margin != wantMargin {
		t.Fatalf("margin = %+v, want %+v", f.Bar.Layout.Margin, wantMargin)
	}
	if !f.Bar.Layout.Height.Px || f.Bar.Layout.Height.Value != 36 {
		t.Fatalf("height = %+v, want 36px", f.Bar.Layout.Height)
	}
	if f.Bar.Layout.ExclusiveZone.Auto || f.Bar.Layout.ExclusiveZone.Value != 0 {
		t.Fatalf("exclusive_zone = %+v, want none (0)", f.Bar.Layout.ExclusiveZone)
	}
	rgb, hasRGB, opacity := f.Bar.ResolvedSurface(false, 1)
	if !hasRGB || rgb != 0x1e1e2e {
		t.Fatalf("surface rgb = %#x (has=%v), want 0x1e1e2e", rgb, hasRGB)
	}
	if opacity < 0.79 || opacity > 0.81 {
		t.Fatalf("surface opacity = %v, want ~0.8", opacity)
	}
	if _, _, opacity := f.Bar.ResolvedSurface(true, 1); opacity != 0 {
		t.Fatalf("shader backdrop opacity = %v, want 0", opacity)
	}
	if f.Theme.Menus.Opacity == nil || *f.Theme.Menus.Opacity != 0.92 {
		t.Fatalf("menus.opacity = %v, want 0.92", f.Theme.Menus.Opacity)
	}
	if f.Theme.Menus.Bg != "#1e1e2e" || f.Theme.Menus.States.Hover.Bg != "#cba6f7" {
		t.Fatalf("menus colors not expanded: bg=%q hover_bg=%q", f.Theme.Menus.Bg, f.Theme.Menus.States.Hover.Bg)
	}
	if f.Theme.Menus.Padding.X != 2 || f.Theme.Menus.Padding.Y != 1 {
		t.Fatalf("menus padding = %+v, want {2, 1}", f.Theme.Menus.Padding)
	}
	if f.Theme.Menus.Effects == nil || len(f.Theme.Menus.Effects.Order) != 1 || f.Theme.Menus.Effects.Order[0] != "glow" {
		t.Fatalf("menus effects = %+v", f.Theme.Menus.Effects)
	}
}

func TestBarGeometryShorthandsAndTransparent(t *testing.T) {
	yaml := `
bar:
  layout: {margin: 12, height: 2, exclusive_zone: 40}
  bg: transparent
theme:
  menus:
    padding: 2
`
	f, issues := Load([]byte(yaml), "test.yaml")
	if len(issues) > 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
	if f.Bar.Layout.Margin != (MarginSettings{Top: 12, Bottom: 12, Left: 12, Right: 12}) {
		t.Fatalf("scalar margin = %+v", f.Bar.Layout.Margin)
	}
	if f.Bar.Layout.Height.Px || f.Bar.Layout.Height.Value != 2 {
		t.Fatalf("cell height = %+v", f.Bar.Layout.Height)
	}
	if f.Bar.Layout.ExclusiveZone.Auto || f.Bar.Layout.ExclusiveZone.Value != 40 {
		t.Fatalf("exclusive_zone = %+v", f.Bar.Layout.ExclusiveZone)
	}
	_, hasRGB, op := f.Bar.ResolvedSurface(false, 1)
	if hasRGB || op != 0 {
		t.Fatalf("transparent bg: hasRGB=%v op=%v", hasRGB, op)
	}
	if f.Theme.Menus.Padding.X != 2 || f.Theme.Menus.Padding.Y != 2 {
		t.Fatalf("scalar menu padding = %+v", f.Theme.Menus.Padding)
	}
}

func TestBarGeometryValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"bad edge", "bar:\n  layout: {edge: diagonal}\n"},
		{"negative margin", "bar:\n  layout: {margin: -4}\n"},
		{"zero height", "bar:\n  layout: {height: 0px}\n"},
		{"bad opacity", "bar:\n  opacity: 1.5\n"},
		{"bad bg", "bar:\n  bg: notacolor\n"},
		{"bad menu opacity", "theme:\n  menus:\n    opacity: -0.1\n"},
		{"bad menu color", "theme:\n  menus:\n    states: {hover: {bg: nope}}\n"},
		{"bad menu key", "theme:\n  menus:\n    bogus: 1\n"},
		{"module-only menu key", "theme:\n  menus:\n    format: x\n"},
		{"old menu style key", "bar:\n  menus:\n    bg: \"#000000\"\n"},
		{"old flat key", "bar:\n  edge: top\n"},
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
  layout: {edge: top, height: 32px, margin: 8}
outputs:
  HDMI-A-1:
    bar:
      layout:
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
	if ov.Bar.Layout.Edge != "bottom" {
		t.Fatalf("override edge = %q, want bottom", ov.Bar.Layout.Edge)
	}
	if !ov.Bar.Layout.Height.Px || ov.Bar.Layout.Height.Value != 44 {
		t.Fatalf("override height = %+v, want 44px", ov.Bar.Layout.Height)
	}
	if ov.Bar.Layout.Margin != (MarginSettings{Bottom: 12}) {
		t.Fatalf("override margin = %+v", ov.Bar.Layout.Margin)
	}
	if ov.Bar.Opacity == nil || *ov.Bar.Opacity != 0.85 {
		t.Fatalf("override opacity = %v, want 0.85", ov.Bar.Opacity)
	}
}

func TestRowsSetHeightWhenUnset(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want int
		px   bool
	}{
		{"bar:\n  layout:\n    rows: 2\n", 2, false},
		{"bar:\n  layout:\n    rows: 3\n    height: 4\n", 4, false},
		{"bar:\n  layout:\n    rows: 2\n    height: \"40px\"\n", 40, true},
		{"bar:\n  layout:\n    edge: top\n", 1, false},
	} {
		f, issues := Load([]byte(tc.yaml), "test.yaml")
		if issues.Fatal() {
			t.Fatalf("%q: unexpected issues: %v", tc.yaml, issues)
		}
		h := f.Bar.Layout.Height
		if h.Value != tc.want || h.Px != tc.px {
			t.Fatalf("%q: height = %d px=%v, want %d px=%v", tc.yaml, h.Value, h.Px, tc.want, tc.px)
		}
	}
}
