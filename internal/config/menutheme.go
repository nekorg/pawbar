// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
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
	Padding   module.Box      `yaml:"padding"`
	Effects   *module.Effects `yaml:"effects"`
	States    MenuStates      `yaml:"states"`
	Separator MenuSeparator   `yaml:"separator"`
	MaxWidth  MenuWidth       `yaml:"max_width"`
}

// MenuWidth is a length or a share of the monitor. Zero is unset.
type MenuWidth struct {
	module.Length
	Percent int
}

func (w *MenuWidth) UnmarshalYAML(n ast.Node) error {
	*w = MenuWidth{}
	bad := errors.New("want cells (48), pixels (\"600px\") or a share of the monitor (\"50%\"), more than 0")
	if !yamlx.IsScalar(n) {
		return bad
	}
	if yamlx.IsNull(n) {
		return nil
	}
	if s, ok := strings.CutSuffix(strings.TrimSpace(yamlx.Text(n)), "%"); ok {
		v, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || v < 1 || v > 100 {
			return errors.New("a share of the monitor goes from \"1%\" to \"100%\"")
		}
		w.Percent = v
		return nil
	}
	if err := w.Length.UnmarshalYAML(n); err != nil || w.Value < 1 {
		return bad
	}
	return nil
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
	if m.Padding.Negative() {
		issues.add(path+".padding", subNodeOr(n, "padding", n), "cannot be negative")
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
