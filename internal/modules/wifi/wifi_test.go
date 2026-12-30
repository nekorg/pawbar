// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import "testing"

func TestPick(t *testing.T) {
	idle := []adapter{{id: "/1", iface: "wlan0"}, {id: "/2", iface: "wlp2s0"}}
	second := []adapter{{id: "/1", iface: "wlan0"}, {id: "/2", iface: "wlp2s0", ssid: "home"}}
	both := []adapter{{id: "/1", iface: "wlan0", ssid: "home"}, {id: "/2", iface: "wlp2s0", ssid: "home"}}
	for _, s := range []struct {
		list      []adapter
		want      string
		shown, id string
	}{
		{nil, "auto", "/1", ""},
		{idle, "auto", "", "/1"},
		{idle, "wlp*", "", "/2"},
		{idle, "wlan9", "", ""},
		{second, "auto", "/1", "/2"},
		{second, "wlan0", "/2", "/1"},
		{both, "auto", "", "/1"},
		{both, "auto", "/2", "/2"},
	} {
		if got := pick(s.list, s.want, s.shown); got.id != s.id {
			t.Errorf("pick(%+v, %s, %s) = %q, want %q", s.list, s.want, s.shown, got.id, s.id)
		}
	}
}
