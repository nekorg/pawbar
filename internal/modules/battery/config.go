// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed battery.yaml
var defaults []byte

type Options struct {
	DischargingIcons []string       `yaml:"discharging_icons"`
	ChargingIcons    []string       `yaml:"charging_icons"`
	ChargedIcon      string         `yaml:"charged_icon"`
	WarnAt           module.Percent `yaml:"warn_at"`
	LowAt            module.Percent `yaml:"low_at"`
}

type data struct {
	Icon    string `ph:"icon" doc:"battery level icon"`
	Bat     int    `ph:"bat" doc:"battery percentage"`
	Hours   int    `ph:"hours" doc:"hours until full/empty"`
	Minutes int    `ph:"minutes" doc:"minutes until full/empty (0-59)"`
}

var (
	warn     = module.State("warn", "battery at or below warn_at")
	low      = module.State("low", "battery at or below low_at")
	charging = module.State("charging", "plugged in and charging")
	charged  = module.State("charged", "fully charged")
)

func init() {
	module.Define(func() *batteryModule { return &batteryModule{} }, module.Def{
		Name:     "battery",
		Doc:      "battery level via upower",
		States:   []module.StateDef{warn, low, charging, charged},
		Defaults: defaults,
	})
}
