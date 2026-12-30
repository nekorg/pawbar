// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import (
	"os"
	"path/filepath"
	"testing"
)

type supply map[string]string

func TestReadSysfs(t *testing.T) {
	bat := func(status string, more supply) supply {
		s := supply{"type": "Battery", "status": status}
		for k, v := range more {
			s[k] = v
		}
		return s
	}
	for name, c := range map[string]struct {
		in          map[string]supply
		pct         float64
		state       uint32
		empty, full int64
		err         bool
	}{
		"energy": {in: map[string]supply{
			"AC":   {"type": "Mains", "online": "0"},
			"BAT1": bat("Discharging", supply{"capacity": "16", "energy_now": "11000000", "energy_full": "70000000", "power_now": "5500000"}),
		}, pct: 16, state: StateDischarging, empty: 7200},
		"charge, charging": {in: map[string]supply{
			"BAT0": bat("Charging", supply{"capacity": "50", "charge_now": "2000000", "charge_full": "4000000", "current_now": "1000000", "voltage_min_design": "11000000"}),
		}, pct: 50, state: StateCharging, full: 7200},
		"below zero": {in: map[string]supply{
			"BAT0": bat("Discharging", supply{"capacity": "50", "energy_now": "10", "energy_full": "20", "power_now": "-10"}),
		}, pct: 50, state: StateDischarging, empty: 3600},
		"two, one idle": {in: map[string]supply{
			"BAT0": bat("Not charging", supply{"capacity": "100", "energy_now": "30", "energy_full": "30", "power_now": "0"}),
			"BAT1": bat("Discharging", supply{"capacity": "0", "energy_now": "0", "energy_full": "10", "power_now": "10"}),
		}, pct: 75, state: StateDischarging, empty: 10800},
		"no rate yet":  {in: map[string]supply{"BAT0": bat("Charging", supply{"capacity": "20", "energy_now": "2", "energy_full": "10", "power_now": "0"})}, pct: 20, state: StateCharging},
		"percent only": {in: map[string]supply{"BAT0": bat("Unknown", supply{"capacity": "20"})}, pct: 20},
		"full":         {in: map[string]supply{"BAT0": bat("Full", supply{"capacity": "100"})}, pct: 100, state: StateFullyCharged},
		"held":         {in: map[string]supply{"BAT0": bat("Not charging", supply{"capacity": "80"})}, pct: 80, state: StatePendingCharge},
		"a mouse":      {in: map[string]supply{"hid": bat("Discharging", supply{"capacity": "80", "scope": "Device"})}, err: true},
		"empty bay":    {in: map[string]supply{"BAT0": bat("Unknown", supply{"capacity": "0", "present": "0"})}, err: true},
	} {
		powerRoot = t.TempDir()
		for dev, files := range c.in {
			_ = os.Mkdir(filepath.Join(powerRoot, dev), 0o755)
			for f, v := range files {
				_ = os.WriteFile(filepath.Join(powerRoot, dev, f), []byte(v+"\n"), 0o644)
			}
		}
		got, err := readSysfs()
		if (err != nil) != c.err {
			t.Errorf("%s: err %v", name, err)
		}
		if err != nil {
			continue
		}
		if got.Percentage != c.pct || got.State != c.state || got.TimeToEmpty != c.empty || got.TimeToFull != c.full {
			t.Errorf("%s: %v%% state %d, %ds to empty, %ds to full", name, got.Percentage, got.State, got.TimeToEmpty, got.TimeToFull)
		}
	}
	powerRoot = filepath.Join(t.TempDir(), "gone")
	if _, err := readSysfs(); err == nil {
		t.Error("a missing directory must be an error")
	}
}
