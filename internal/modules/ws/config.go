// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ws

import (
	_ "embed"

	"github.com/nekorg/pawbar/pkg/module"
)

//go:embed ws.yaml
var defaults []byte

type Options struct {
	// CurrentOnly renders only what is on screen: the focused workspace,
	// plus the displayed one on any other monitor being shown. Toggle it
	// at runtime with a user state that overrides it, e.g.:
	//
	//	states:
	//	  focus: { current_only: true }
	//	on:
	//	  right: { cycle: [focus] }
	CurrentOnly bool `yaml:"current_only"`
	// Monitor selects whose workspaces to show: "self" (the monitor this
	// bar is on), "all", or an output name.
	Monitor string `yaml:"monitor"`
}

type data struct {
	WS string `ph:"ws" doc:"workspace name"`
}

// per-segment states
var (
	urgent  = module.State("urgent", "workspace has an urgent window (per segment)")
	active  = module.State("active", "the focused workspace (per segment)")
	visible = module.State("visible", "on screen on its monitor, but not focused (per segment)")
	special = module.State("special", "a special/scratchpad workspace (per segment)")
)

func init() {
	module.Define(func() *wsModule { return &wsModule{} }, module.Def{
		Name:            "ws",
		Doc:             "workspaces (hyprland, i3/sway); click a workspace to switch",
		States:          []module.StateDef{urgent, active, visible, special},
		Defaults:        defaults,
		AttachedEffects: []string{"spring"},
	}, module.Verb("goto", "switch to the workspace under the pointer", (*wsModule).gotoWS))
}
