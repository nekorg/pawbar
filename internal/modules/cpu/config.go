// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cpu

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed cpu.yaml
var defaults []byte

type Options struct {
	Tick       module.Duration `yaml:"tick"`
	WarnAt     module.Percent  `yaml:"warn_at"`
	CriticalAt module.Percent  `yaml:"critical_at"`
	For        module.Duration `yaml:"for"`
}

type data struct {
	Percent int `ph:"percent" doc:"usage percentage"`
}

var (
	warn     = module.State("warn", "usage stayed at or above warn_at for as long as `for`")
	critical = module.State("critical", "usage stayed at or above critical_at for as long as `for`")
)

func init() {
	module.Define(func() *cpuModule { return &cpuModule{} }, module.Def{
		Name:     "cpu",
		Doc:      "cpu usage percentage",
		States:   []module.StateDef{warn, critical},
		Defaults: defaults,
	})
}
