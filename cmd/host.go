// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/hold"
	"github.com/nekorg/pawbar/internal/session"
	"github.com/nekorg/pawbar/pkg/menus"
)

// hostOverrides is the kitty tuning every pawbar panel needs. In a shared
// instance this is instance-wide, which is fine because the instance is ours:
// nothing else draws in it.
//
// Panels in a shared instance cannot carry their own -o, so anything a bar or
// a menu depends on has to be here. The bar's own list and the menu host's
// used to be separate; menus need strictly more, so theirs is the base.
func hostOverrides(extra []string) []string {
	o := slices.Clone(menus.PanelOverrides)
	// Menus no longer get --config NONE in a shared instance, so the parts
	// of a user's kitty.conf that would move a panel around or make it
	// see-through are pinned here instead.
	o = append(o,
		"window_margin_width=0",
		"background_opacity=1",
		// lets the menu catchers alone drop to 0, see menus.Catchers
		"dynamic_background_opacity=yes",
	)
	return append(o, extra...)
}

// fontOverride pins the panel font family when the config names one. It also
// makes the font known by construction, so the text shaper does not have to
// work out which face a panel ended up with.
func fontOverride(font string) []string {
	if font == "" {
		return nil
	}
	return []string{"font_family=" + font}
}

// hostOptions describe the kitty instance. shaders goes last so the user's
// overrides cannot unload the effects pawbar checked for.
func hostOptions(k config.KittySettings, kittyVer [3]int, font string, shaders []string) []katnip.Option {
	return []katnip.Option{
		katnip.WithSocket(session.RuntimePath("kitty")),
		katnip.WithConfigFile(k.ConfigFile()),
		katnip.WithOverrides(instanceOverrides(k, kittyVer, font, shaders)...),
		// keyed to this session so a second compositor session, or a stray
		// kitty --single-instance, never lands in our instance
		katnip.WithInstanceGroup("pawbar-" + session.Key()),
		katnip.WithKitty(k.Command),
		katnip.WithHolder(hold.Holder()),
	}
}

func instanceOverrides(k config.KittySettings, kittyVer [3]int, font string, shaders []string) []string {
	ov := hostOverrides(append(append(inputDelayOverride(kittyVer), fontOverride(font)...), k.Overrides...))
	// pawbar reloads kitty.conf itself, see supervisor.reloadKitty
	ov = append(ov, "auto_reload_config=-1")
	return append(ov, shaders...)
}

// inputDelayGone is the kitty that parses output on arrival and warns on
// every start when input_delay is passed. master builds report the last
// release until 1.0 ships, so they still get it, and still warn.
var inputDelayGone = [3]int{1, 0, 0}

// inputDelayOverride stops kitty before 1.0 sitting on our bytes for 3ms
// before parsing. safe to drop the delay: vaxis wraps every frame in DECSET
// 2026, so a frame is never torn. an unknown version keeps it.
func inputDelayOverride(kittyVer [3]int) []string {
	if kittyVer != ([3]int{}) && slices.Compare(kittyVer[:], inputDelayGone[:]) >= 0 {
		return nil
	}
	return []string{"input_delay=0"}
}

// kittyConfigPath is the kitty.conf the instance reads, empty when it reads
// none. Files it includes are not followed.
func kittyConfigPath(k config.KittySettings) string {
	switch f := k.ConfigFile(); f {
	case "NONE":
		return ""
	case "":
	default:
		return f
	}
	if d := os.Getenv("KITTY_CONFIG_DIRECTORY"); d != "" {
		return filepath.Join(d, "kitty.conf")
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "kitty", "kitty.conf")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "kitty", "kitty.conf")
}
