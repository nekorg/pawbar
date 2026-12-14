// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package builtin registers every built-in module with the SDK registry.
// The main package blank-imports it; a new module's package goes in the
// import list below.
package builtin

import (
	_ "github.com/nekorg/pawbar/internal/modules/backlight"
	_ "github.com/nekorg/pawbar/internal/modules/battery"
	_ "github.com/nekorg/pawbar/internal/modules/bluetooth"
	_ "github.com/nekorg/pawbar/internal/modules/clock"
	_ "github.com/nekorg/pawbar/internal/modules/cpu"
	_ "github.com/nekorg/pawbar/internal/modules/custom"
	_ "github.com/nekorg/pawbar/internal/modules/disk"
	_ "github.com/nekorg/pawbar/internal/modules/exec"
	_ "github.com/nekorg/pawbar/internal/modules/idleinhibitor"
	_ "github.com/nekorg/pawbar/internal/modules/locale"
	_ "github.com/nekorg/pawbar/internal/modules/mpris"
	_ "github.com/nekorg/pawbar/internal/modules/net"
	_ "github.com/nekorg/pawbar/internal/modules/powerprofiles"
	_ "github.com/nekorg/pawbar/internal/modules/ram"
	_ "github.com/nekorg/pawbar/internal/modules/sessioncontrols"
	_ "github.com/nekorg/pawbar/internal/modules/tray"
	_ "github.com/nekorg/pawbar/internal/modules/volume"
	_ "github.com/nekorg/pawbar/internal/modules/wifi"
	_ "github.com/nekorg/pawbar/internal/modules/window"
	_ "github.com/nekorg/pawbar/internal/modules/ws"
	"github.com/nekorg/pawbar/pkg/module"
)

func init() {
	// gap is the only punctuation module: written between two entries it
	// overrides bar.layout.gap at that join, and `- gap: ""` joins them flush.
	// It replaces the old sep and space, which differed only in default
	// text; config.removedModules points the way for existing configs.
	module.Register(module.Spacer("gap", " "))
}
