// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package uevent

import "testing"

func TestSubsystem(t *testing.T) {
	for line, want := range map[string]string{
		"!system=ACPI subsystem=ACAD type=\\_SB_.AC0_ notify=0x01\n":  "power_supply",
		"!system=ACPI subsystem=CMBAT type=\\_SB_.BAT0 notify=0x80\n": "power_supply",
		"!system=IFNET subsystem=em0 type=LINK_UP\n":                  "em0",
		"+uhid0 at bus=1 on uhub0\n":                                  "",
	} {
		if got := subsystem(line); got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}
