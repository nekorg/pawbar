// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package window

import (
	_ "embed"
	"fmt"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

//go:embed window.yaml
var defaults []byte

type Options struct {
	// Monitor selects which window to follow: "self" (the one this bar's
	// monitor is showing, focused or not), "focused" (whichever window
	// has focus, wherever it is), or an output name.
	Monitor Monitor `yaml:"monitor"`
}

type Monitor string

const (
	monitorSelf    Monitor = "self"
	monitorFocused Monitor = "focused"
)

func (m *Monitor) UnmarshalYAML(n ast.Node) error {
	var s string
	if err := yamlx.Decode(n, &s); err != nil {
		return err
	}
	// ws takes all, but there is only one window to show
	if s == "" || s == "all" {
		return fmt.Errorf("%q is not a monitor. use %q, %q or a name such as DP-1", s, monitorSelf, monitorFocused)
	}
	*m = Monitor(s)
	return nil
}

type data struct {
	Title        string `ph:"title" doc:"window title"`
	Class        string `ph:"class" doc:"window class (app_id on sway)"`
	InitialTitle string `ph:"initial_title" doc:"title the window opened with (hyprland)"`
	InitialClass string `ph:"initial_class" doc:"class the window opened with (hyprland)"`
	Workspace    string `ph:"workspace" doc:"name of the workspace it is on"`
	Pid          int    `ph:"pid" doc:"process id (hyprland, sway)"`
	Xwayland     bool   `ph:"xwayland" doc:"true for an x11 window under xwayland"`
}

var (
	empty      = module.State("empty", "no window on show")
	floating   = module.State("floating", "the window floats")
	fullscreen = module.State("fullscreen", "the window is fullscreen")
	pinned     = module.State("pinned", "the window is pinned (sticky on i3/sway)")
	grouped    = module.State("grouped", "the window is in a group (tabbed or stacked on i3/sway)")
)

func init() {
	module.Define(func() *windowModule { return &windowModule{} }, module.Def{
		Name:     "window",
		Doc:      "the window on show (hyprland, i3/sway)",
		States:   []module.StateDef{empty, floating, fullscreen, pinned, grouped},
		Defaults: defaults,
	})
}
