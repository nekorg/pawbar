// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package netspeed

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed netspeed.yaml
var defaults []byte

type Options struct {
	Tick      module.Duration `yaml:"tick"`
	Interface string          `yaml:"interface"`
	Scale     module.Scale    `yaml:"unit"`
	UseSI     bool            `yaml:"use_si"`
	Bits      bool            `yaml:"bits"`
	Smoothing float64         `yaml:"smoothing"`
}

type data struct {
	Down      string  `ph:"down" doc:"download rate, scaled, like 363kB"`
	Up        string  `ph:"up" doc:"upload rate, scaled"`
	Total     string  `ph:"total" doc:"download plus upload, scaled"`
	DownBps   float64 `ph:"down_bps" doc:"download rate in bytes per second, whatever bits says"`
	UpBps     float64 `ph:"up_bps" doc:"upload rate in bytes per second"`
	TotalBps  float64 `ph:"total_bps" doc:"download plus upload in bytes per second"`
	Interface string  `ph:"interface" doc:"measured interfaces, comma separated"`
	Count     int     `ph:"count" doc:"how many interfaces are measured"`
}

var disconnected = module.State("disconnected", "no measured interface is up")

func init() {
	module.Define(func() *netModule { return &netModule{} }, module.Def{
		Name:     "netspeed",
		Doc:      "network throughput",
		States:   []module.StateDef{disconnected},
		Defaults: defaults,
	})
}
