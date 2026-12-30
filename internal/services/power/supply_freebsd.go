// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package power

import "golang.org/x/sys/unix"

// onBattery is false on a computer without acpi, it has no battery either.
func onBattery() bool {
	line, err := unix.SysctlUint32("hw.acpi.acline")
	return err == nil && line == 0
}
