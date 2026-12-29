// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"sync/atomic"
	"time"
)

// DefaultClickInterval is the desktops' usual double click interval, where
// kitty would take 500ms on wayland
const DefaultClickInterval = 400 * time.Millisecond

// clickIntervalNs is what kitty counts clicks with, set once it starts
var clickIntervalNs atomic.Int64

// SetClickInterval is for the app, once it knows how kitty starts.
func SetClickInterval(d time.Duration) { clickIntervalNs.Store(int64(d)) }

func clickInterval() time.Duration {
	if d := time.Duration(clickIntervalNs.Load()); d > 0 {
		return d
	}
	return DefaultClickInterval
}

// inheritedOpacity is kitty.conf's background_opacity, which the bar, menus
// and tooltips take when pawbar.yaml doesn't set one. catchers stay at 0.
var inheritedOpacity atomic.Pointer[float64]

// SetKittyOpacity is for the app, on every read of kitty.conf.
func SetKittyOpacity(v float64) { inheritedOpacity.Store(&v) }

func kittyOpacity() float64 {
	if p := inheritedOpacity.Load(); p != nil {
		return *p
	}
	return 1
}
