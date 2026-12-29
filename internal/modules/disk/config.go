// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package disk

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed disk.yaml
var defaults []byte

type Options struct {
	Tick       module.Duration `yaml:"tick"`
	Path       string          `yaml:"path"`
	Icon       module.Icon     `yaml:"icon"`
	UseSI      bool            `yaml:"use_si"`
	Scale      module.Scale    `yaml:"unit"`
	WarnAt     module.Percent  `yaml:"warn_at"`
	CriticalAt module.Percent  `yaml:"critical_at"`
}

type data struct {
	Icon    string  `ph:"icon" doc:"module icon"`
	Used    float64 `ph:"used" doc:"used space in the selected unit"`
	Free    float64 `ph:"free" doc:"free space in the selected unit"`
	Total   float64 `ph:"total" doc:"total space in the selected unit"`
	UsedPct int     `ph:"used_pct" doc:"used percentage"`
	FreePct int     `ph:"free_pct" doc:"free percentage"`
	Unit    string  `ph:"unit" doc:"selected unit name"`
}

var (
	warn     = module.State("warn", "usage at or above warn_at")
	critical = module.State("critical", "usage at or above critical_at")
)

func init() {
	module.Define(func() *diskModule { return &diskModule{} }, module.Def{
		Name:     "disk",
		Doc:      "filesystem usage for a mountpoint",
		States:   []module.StateDef{warn, critical},
		Defaults: defaults,
	})
}
