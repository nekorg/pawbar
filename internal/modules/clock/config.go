// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package clock

import (
	_ "embed"
	"time"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed clock.yaml
var defaults []byte

type Options struct {
	Tick     module.Duration `yaml:"tick"`
	AutoTick bool            `yaml:"auto_tick"`
}

type data struct {
	Time time.Time `ph:"time" doc:"current time (spec is a strftime layout)"`
}

func init() {
	module.Define(func() *clockModule { return &clockModule{} }, module.Def{
		Name:     "clock",
		Doc:      "wall-clock date/time",
		Defaults: defaults,
	}, module.Verb("calendar", "open the calendar menu at the pointer", (*clockModule).calendar, module.Menu))
}
