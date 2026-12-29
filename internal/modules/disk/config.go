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
	UseSI      bool            `yaml:"use_si"`
	Scale      module.Scale    `yaml:"unit"`
	WarnAt     module.Percent  `yaml:"warn_at"`
	CriticalAt module.Percent  `yaml:"critical_at"`
}

type data struct {
	Used        float64 `ph:"used" doc:"used space in the selected unit"`
	Free        float64 `ph:"free" doc:"free space in the selected unit"`
	Total       float64 `ph:"total" doc:"total space in the selected unit"`
	Percent     int     `ph:"percent" doc:"used percentage"`
	FreePercent int     `ph:"free_percent" doc:"free percentage"`
	Unit        string  `ph:"unit" doc:"selected unit name"`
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
