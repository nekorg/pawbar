// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package backlight

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed backlight.yaml
var defaults []byte

type Options struct {
	Icons []string `yaml:"icons"`

	// Backend selects how brightness is reached: auto, sysfs or ddc. To
	// vary it per monitor, put the entry under a top-level `outputs:`
	// section — that mechanism already narrows the config before a module
	// is built.
	Backend Mode `yaml:"backend"`

	// Monitor is the output to control: "self" for the one this bar is
	// pinned to, or a connector name.
	Monitor string `yaml:"monitor"`

	// Tick is how often a DDC display is re-read. A monitor changed with
	// its own buttons announces nothing, so noticing means asking; 0
	// disables it. Unused by the sysfs backend, which gets udev events.
	Tick module.Duration `yaml:"tick"`
}

type data struct {
	Icon    string `ph:"icon" doc:"brightness level icon"`
	Percent int    `ph:"percent" doc:"brightness percentage"`
	Now     int    `ph:"now" doc:"raw brightness value"`
	Max     int    `ph:"max" doc:"raw maximum brightness"`
	Backend string `ph:"backend" doc:"resolved backend: sysfs or ddc"`
}

func init() {
	module.Define(func() *backlightModule { return &backlightModule{} }, module.Def{
		Name:            "backlight",
		Doc:             "screen brightness via sysfs/logind or DDC/CI",
		Defaults:        defaults,
		AttachedEffects: []string{"meter"},
	},
		module.Verb("change", "change the brightness by +5 or -5, or set it to 50", (*backlightModule).change, module.Smooth, module.LevelArg),
	)
}
