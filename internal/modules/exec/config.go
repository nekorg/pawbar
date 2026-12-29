// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package exec

import (
	_ "embed"
	"errors"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

//go:embed exec.yaml
var defaults []byte

type Options struct {
	Command    Command         `yaml:"command"`
	Tick       module.Duration `yaml:"tick"`
	Continuous bool            `yaml:"continuous"`
	Timeout    module.Duration `yaml:"timeout"`
	JSON       bool            `yaml:"json"`
}

// Command is argv: a string runs through sh -c, a list runs as is.
type Command []string

func (c *Command) UnmarshalYAML(n ast.Node) error {
	if yamlx.IsSeq(n) {
		var argv []string
		if err := yamlx.Decode(n, &argv); err != nil {
			return err
		}
		if len(argv) == 0 || argv[0] == "" {
			return errors.New("command list is empty")
		}
		*c = argv
		return nil
	}
	var s string
	if err := yamlx.Decode(n, &s); err != nil {
		return err
	}
	if strings.TrimSpace(s) == "" {
		return errors.New("command is empty")
	}
	*c = Command{"sh", "-c", s}
	return nil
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
