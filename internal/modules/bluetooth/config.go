// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bluetooth

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed bluetooth.yaml
var defaults []byte

type data struct {
	Device string `ph:"device" doc:"connected device name"`
}

var (
	disconnected = module.State("disconnected", "adapter powered, no device connected")
	off          = module.State("off", "adapter is powered off")
)

func init() {
	module.Define(func() *bluetoothModule { return &bluetoothModule{} }, module.Def{
		Name:     "bluetooth",
		Doc:      "bluetooth adapter/device status via bluez",
		States:   []module.StateDef{disconnected, off},
		Defaults: defaults,
	})
}
