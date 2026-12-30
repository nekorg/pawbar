// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package power

import (
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/services/uevent"
)

// a variable for the tests
var tick = 30 * time.Second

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
