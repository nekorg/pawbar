// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
	"github.com/nekorg/pawbar/pkg/module"
)

// MenuStyle is how a menu item looks. At the top of theme.menus it is an
// item in no state, which is also what fills the panel.
type MenuStyle struct {
	Bg        string `yaml:"bg"`
	Fg        string `yaml:"fg"`
	Bold      *bool  `yaml:"bold"`
	Italic    *bool  `yaml:"italic"`
	Underline *bool  `yaml:"underline"`
	Dim       *bool  `yaml:"dim"`
}

// MenuTheme is theme.menus: the look of every menu and tooltip panel.
type MenuTheme struct {
	MenuStyle
	Opacity   *float64        `yaml:"opacity"`
	Padding   MenuPadding     `yaml:"padding"`
	Effects   *module.Effects `yaml:"effects"`
	States    MenuStates      `yaml:"states"`
	Separator MenuSeparator   `yaml:"separator"`
}

// MenuStates style an item while hovered, pressed or disabled, over the
// base style.
type MenuStates struct {
	Hover    MenuStyle `yaml:"hover"`
	Pressed  MenuStyle `yaml:"pressed"`
	Disabled MenuStyle `yaml:"disabled"`
}

// MenuSeparator styles separator rows.
type MenuSeparator struct {
	Fg string `yaml:"fg"`
}

func (m MenuTheme) validate(n ast.Node, path string, issues *Issues) {
	if m.Opacity != nil && (*m.Opacity < 0 || *m.Opacity > 1) {
		issues.add(path+".opacity", subNodeOr(n, "opacity", n), "must be between 0 and 1, got %v", *m.Opacity)
	}
	if m.Padding.X < 0 || m.Padding.Y < 0 {
		issues.add(path+".padding", subNodeOr(n, "padding", n), "cannot be negative, got %d, %d", m.Padding.X, m.Padding.Y)
	}
	color := func(at ast.Node, p, key, v string) {
		if v == "" {
			return
		}
		if _, err := ParseSurfaceColor(v); err != nil {
			issues.add(p+"."+key, subNodeOr(at, key, at), "%v", err)
		}
	}
	style := func(at ast.Node, p string, s MenuStyle) {
		color(at, p, "bg", s.Bg)
		color(at, p, "fg", s.Fg)
	}
	style(n, path, m.MenuStyle)
	states := yamlx.Sub(n, "states")
	style(subNodeOr(states, "hover", n), path+".states.hover", m.States.Hover)
	style(subNodeOr(states, "pressed", n), path+".states.pressed", m.States.Pressed)
	style(subNodeOr(states, "disabled", n), path+".states.disabled", m.States.Disabled)
	sep := subNodeOr(n, "separator", n)
	color(sep, path+".separator", "fg", m.Separator.Fg)
}
