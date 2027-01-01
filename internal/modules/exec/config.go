// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package exec

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed exec.yaml
var defaults []byte

type Options struct {
	Command    module.Command  `yaml:"command"`
	Tick       module.Duration `yaml:"tick"`
	Continuous bool            `yaml:"continuous"`
	Timeout    module.Duration `yaml:"timeout"`
	JSON       bool            `yaml:"json"`
}

var (
	failed = module.State("failed", "the last run exited non-zero or timed out")
	empty  = module.State("empty", "the output is empty")
)

func init() {
	module.Define(func() *execModule { return &execModule{} }, module.Def{
		Name:     "exec",
		Doc:      "output of a command",
		States:   []module.StateDef{failed, empty},
		Defaults: defaults,
	},
		module.Verb("refresh", "run now; restarts a continuous command", (*execModule).refresh),
	)
}
