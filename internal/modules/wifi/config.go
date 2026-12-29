// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed wifi.yaml
var defaults []byte

type Options struct {
	Tick        module.Duration `yaml:"tick"`
	DeviceIndex int             `yaml:"device_index"`
	Icons       []string        `yaml:"icons"`
}

type data struct {
	Icon      string `ph:"icon" doc:"signal strength icon"`
	SSID      string `ph:"ssid" doc:"connected network name"`
	Interface string `ph:"interface" doc:"wireless interface name"`
	Strength  int    `ph:"strength" doc:"signal strength percentage"`
}

var disconnected = module.State("disconnected", "no active access point")

func init() {
	module.Define(func() *wifiModule { return &wifiModule{} }, module.Def{
		Name:     "wifi",
		Doc:      "wifi status via NetworkManager",
		States:   []module.StateDef{disconnected},
		Defaults: defaults,
	})
}
