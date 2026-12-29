// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package power

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/uevent"
)

// variables for the tests
var (
	supplies = "/sys/class/power_supply"
	tick     = 30 * time.Second
)

// onBattery is upower's rule: a battery discharges and no charger is online.
func onBattery() bool {
	entries, _ := os.ReadDir(supplies)
	draining := false
	for _, e := range entries {
		at := func(key string) string {
			b, _ := os.ReadFile(filepath.Join(supplies, e.Name(), key))
			return strings.TrimSpace(string(b))
		}
		// scope Device is a mouse, a headset or a port that feeds one
		if at("scope") == "Device" {
			continue
		}
		switch at("type") {
		case "Battery", "UPS":
			draining = draining || at("status") == "Discharging"
		default:
			if on := at("online"); on != "" && on != "0" {
				return false
			}
		}
	}
	return draining
}

// kernel says when to call onBattery again: on every uevent, and on a tick
// for drivers that change the status without one.
type kernel struct {
	events chan struct{}
	ticker *time.Ticker
	stop   func()
}

func watchKernel() *kernel {
	k := &kernel{events: make(chan struct{}, 1), ticker: time.NewTicker(tick)}
	conn, err := uevent.Source("power_supply").Open(func(struct{}) {
		select {
		case k.events <- struct{}{}:
		default:
		}
	})
	if err != nil {
		logging.Log.Warn().Msgf("power: %v, checking every %v", err, tick)
	}
	k.stop = func() {
		k.ticker.Stop()
		if conn != nil {
			conn.Stop()
		}
	}
	return k
}
