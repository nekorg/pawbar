// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

//go:embed battery.yaml
var defaults []byte

// Backend is where the battery is read from.
type Backend string

const (
	BackendAuto   Backend = "auto" // upower, sysfs without it
	BackendUPower Backend = "upower"
	BackendSysfs  Backend = "sysfs"
)

func (b *Backend) UnmarshalYAML(n ast.Node) error {
	var raw string
	if err := yamlx.Decode(n, &raw); err != nil {
		return err
	}
	switch v := Backend(strings.ToLower(raw)); v {
	case BackendAuto, BackendUPower, BackendSysfs:
		*b = v
		return nil
	}
	return fmt.Errorf("%q is not a valid backend. valid options are [%q, %q, %q]",
		raw, BackendAuto, BackendUPower, BackendSysfs)
}

type Options struct {
	Icons      []string       `yaml:"icons"`
	WarnAt     module.Percent `yaml:"warn_at"`
	CriticalAt module.Percent `yaml:"critical_at"`
	Backend    Backend        `yaml:"backend"`
}

type data struct {
	Icon    string `ph:"icon" doc:"battery level icon"`
	Percent int    `ph:"percent" doc:"battery percentage"`
	Hours   int    `ph:"hours" doc:"hours until full/empty"`
	Minutes int    `ph:"minutes" doc:"minutes until full/empty (0-59)"`
}

var (
	warn     = module.State("warn", "battery at or below warn_at")
	critical = module.State("critical", "battery at or below critical_at")
	charging = module.State("charging", "plugged in and charging")
	charged  = module.State("charged", "fully charged")
)

func init() {
	module.Define(func() *batteryModule { return &batteryModule{} }, module.Def{
		Name:     "battery",
		Doc:      "battery level via upower or sysfs",
		States:   []module.StateDef{warn, critical, charging, charged},
		Defaults: defaults,
	})
}
