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
	Tick    module.Duration `yaml:"tick"`
	HighAt  module.Percent  `yaml:"high_at"`
	HighFor module.Duration `yaml:"high_for"`
}

type data struct {
	CPU int `ph:"cpu" doc:"usage percentage"`
}

var high = module.State("high", "usage stayed above high_at for high_for")

func init() {
	module.Define(func() *cpuModule { return &cpuModule{} }, module.Def{
		Name:     "cpu",
		Doc:      "cpu usage percentage",
		States:   []module.StateDef{high},
		Defaults: defaults,
	})
}
