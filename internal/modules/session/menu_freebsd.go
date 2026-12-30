// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package session

import (
	"os"
	"os/exec"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
)

// sessionMenu builds the session-controls menu. There is no logind, but
// members of the operator group may do all of this with the base system.
func sessionMenu() *menu.List {
	logout := menu.Item{Glyph: "󰍃", Label: "Logout"}
	switch {
	case os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "":
		logout.OnClick = run("hyprctl", "dispatch", "exit")
	case os.Getenv("SWAYSOCK") != "":
		logout.OnClick = run("swaymsg", "exit")
	default:
		logout.Disabled = true
	}
	return &menu.List{Items: []menu.Item{
		{Glyph: "󰜉", Label: "Reboot", OnClick: run("/sbin/shutdown", "-r", "now")},
		{Glyph: "", Label: "Poweroff", OnClick: run("/sbin/shutdown", "-p", "now")},
		{Glyph: "󰤄", Label: "Suspend", OnClick: run("/usr/sbin/acpiconf", "-s", "3")},
		logout,
	}}
}

func run(name string, args ...string) func() {
	return func() {
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			logging.Log.Error().Msgf("session menu: %s: %v: %s", name, err, out)
		}
	}
}
