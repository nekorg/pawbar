// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package window

import (
	_ "embed"

	"github.com/nekorg/pawbar/pkg/module"
)

//go:embed window.yaml
var defaults []byte

type Options struct {
	// Monitor selects which window to follow: "self" (the one this bar's
	// monitor is showing, focused or not) or "focused" (whichever window
	// has focus, wherever it is).
	Monitor string `yaml:"monitor"`
}

type data struct {
	Title string `ph:"title" doc:"focused window title"`
	Class string `ph:"class" doc:"focused window class"`
}

// classChip is a per-segment state: it styles the class chip before the title.
var classChip = module.State("class", "the window-class chip segment")

func init() {
	module.Define(func() *windowModule { return &windowModule{} }, module.Def{
		Name:     "window",
		Doc:      "focused window title (hyprland, i3/sway)",
		States:   []module.StateDef{classChip},
		Defaults: defaults,
	})
}
