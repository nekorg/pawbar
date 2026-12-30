// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package battery

import "testing"

func TestBattery(t *testing.T) {
	for _, c := range []struct {
		life, minutes int32
		state         uint32
		plugged       bool
		want          uint32
		left          int64
	}{
		{62, 90, 1, false, StateDischarging, 5400},
		{4, -1, 5, false, StateDischarging, 0},
		{62, -1, 2, true, StateCharging, 0},
		{100, -1, 0, true, StateFullyCharged, 0},
		{80, -1, 0, true, StatePendingCharge, 0},
	} {
		got, err := battery(c.life, c.minutes, c.state, c.plugged)
		if err != nil || got.State != c.want || got.TimeToEmpty != c.left || got.Percentage != float64(c.life) {
			t.Errorf("%+v: got %+v %v", c, got, err)
		}
	}
	if _, err := battery(-1, -1, 7, true); err == nil {
		t.Error("a missing battery was read")
	}
}
