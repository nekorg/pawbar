// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// powerRoot is a variable so tests can point it at a temporary tree.
var powerRoot = "/sys/class/power_supply"

// sysfsTick is how often the kernel is asked. it announces the charger, but
// not every percent.
const sysfsTick = 30 * time.Second

// readSysfs sums up the computer's batteries like upower's display device.
func readSysfs() (UPowerDevice, error) {
	dev := UPowerDevice{Type: DeviceBattery, PowerSupply: true, IsPresent: true}
	entries, err := os.ReadDir(powerRoot)
	if err != nil {
		return dev, err
	}

	var now, full, rate, pcts float64
	n, metered := 0, 0
	states := map[string]int{}
	for _, e := range entries {
		at := func(key string) string {
			b, _ := os.ReadFile(filepath.Join(powerRoot, e.Name(), key))
			return strings.TrimSpace(string(b))
		}
		num := func(key string) float64 {
			v, _ := strconv.ParseFloat(at(key), 64)
			return v
		}
		if t := at("type"); t != "Battery" && t != "UPS" {
			continue
		}
		// scope Device is a mouse or a headset
		if at("scope") == "Device" || at("present") == "0" {
			continue
		}

		// µWh and µW, or µAh and µA for drivers that count charge
		bnow, bfull, brate := num("energy_now"), num("energy_full"), num("power_now")
		if bfull == 0 {
			volt := num("voltage_min_design")
			if volt == 0 {
				volt = num("voltage_now")
			}
			volt /= 1e6
			bnow, bfull, brate = num("charge_now")*volt, num("charge_full")*volt, num("current_now")*volt
		}
		pct, err := strconv.ParseFloat(at("capacity"), 64)
		if err != nil {
			if bfull == 0 {
				continue
			}
			pct = 100 * bnow / bfull
		}
		if bfull > 0 {
			metered++
		}
		n++
		pcts += pct
		now += bnow
		full += bfull
		rate += max(brate, -brate) // some drivers discharge below zero
		states[at("status")]++
	}
	if n == 0 {
		return dev, errors.New("no battery in " + powerRoot)
	}

	dev.Percentage = pcts / float64(n)
	if n > 1 && metered == n {
		dev.Percentage = 100 * now / full
	}
	dev.Percentage = max(0, min(dev.Percentage, 100))

	switch {
	case states["Discharging"] > 0:
		dev.State = StateDischarging
		dev.TimeToEmpty = seconds(now, rate)
	case states["Charging"] > 0:
		dev.State = StateCharging
		dev.TimeToFull = seconds(full-now, rate)
	case states["Full"] == n:
		dev.State = StateFullyCharged
	case states["Not charging"] > 0:
		dev.State = StatePendingCharge
	}
	return dev, nil
}

// seconds until energy is used up or filled at rate, 0 when there is no
// sensible answer.
func seconds(energy, rate float64) int64 {
	if energy <= 0 || rate <= 0 {
		return 0
	}
	if h := energy / rate; h < 240 {
		return int64(h * 3600)
	}
	return 0
}
