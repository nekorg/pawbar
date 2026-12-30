// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package wifi

import (
	"testing"
	"unsafe"
)

func TestRequestSize(t *testing.T) {
	// the ioctl numbers have the size in them
	if n := unsafe.Sizeof(ieee80211req{}); n != siocg80211>>16&0x1fff {
		t.Errorf("ieee80211req is %d bytes", n)
	}
	if n := unsafe.Sizeof(ifmediareq{}); n != siocgifmedia>>16&0x1fff {
		t.Errorf("ifmediareq is %d bytes", n)
	}
}

func TestPercent(t *testing.T) {
	for _, c := range []struct{ rssi, noise, want int }{
		{0, -95, 30},
		{70, -95, 60},
		{70, 0, 60},
		{127, -80, 100},
	} {
		if got := percent(c.rssi, c.noise); got != c.want {
			t.Errorf("percent(%d, %d) = %d, want %d", c.rssi, c.noise, got, c.want)
		}
	}
}

func TestAdapters(t *testing.T) {
	s, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	list, err := s.adapters()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.ssid == "" {
			t.Logf("%s is not connected", a.iface)
			continue
		}
		p, err := a.signal()
		if err != nil {
			t.Errorf("%s: %v", a.iface, err)
		}
		t.Logf("%s is on %q at %d%%", a.iface, a.ssid, p)
	}
}
