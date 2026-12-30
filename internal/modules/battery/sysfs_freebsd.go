// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import (
	"errors"

	"golang.org/x/sys/unix"
)

// what hw.acpi.battery.state is made of, from acpiio.h
const (
	battDischarging = 1
	battCharging    = 2
	battMissing     = 7
)

// readSysfs reads what acpi(4) says about all batteries together.
func readSysfs() (UPowerDevice, error) {
	life, err := unix.SysctlUint32("hw.acpi.battery.life")
	if err != nil {
		return UPowerDevice{}, errors.New("no battery in hw.acpi.battery")
	}
	state, _ := unix.SysctlUint32("hw.acpi.battery.state")
	minutes, _ := unix.SysctlUint32("hw.acpi.battery.time")
	plugged, _ := unix.SysctlUint32("hw.acpi.acline")
	return battery(int32(life), int32(minutes), state, plugged == 1)
}

func battery(life, minutes int32, state uint32, plugged bool) (UPowerDevice, error) {
	dev := UPowerDevice{Type: DeviceBattery, PowerSupply: true, IsPresent: true}
	if state&battMissing == battMissing || life < 0 {
		return dev, errors.New("the battery is not there")
	}
	dev.Percentage = float64(min(life, 100))
	switch {
	case state&battDischarging != 0:
		dev.State = StateDischarging
		dev.TimeToEmpty = int64(max(minutes, 0)) * 60 // -1 is unknown
	case state&battCharging != 0:
		dev.State = StateCharging
	case life >= 100:
		dev.State = StateFullyCharged
	case plugged:
		dev.State = StatePendingCharge
	}
	return dev, nil
}
