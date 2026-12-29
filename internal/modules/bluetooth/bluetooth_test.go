// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bluetooth

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestRead(t *testing.T) {
	objs := objects{"/hci0": {"org.bluez.Adapter1": {"Powered": dbus.MakeVariant(true)}}}
	dev := func(path dbus.ObjectPath, name string, on bool) {
		objs[path] = map[string]map[string]dbus.Variant{"org.bluez.Device1": {
			"Name": dbus.MakeVariant(name), "Connected": dbus.MakeVariant(on),
		}}
	}
	want := func(m *bluetoothModule, name string) {
		t.Helper()
		if err := m.read(objs); err != nil {
			t.Fatal(err)
		}
		if m.device != name || (m.path == "") != (name == "") || !m.powered {
			t.Fatalf("got %+v, want %q", m, name)
		}
	}
	dev("/a", "speaker", false)
	dev("/b", "phone", false)
	dev("/c", "mouse", true)
	dev("/d", "headset", true)
	// map order is random, so one try proves nothing
	for range 50 {
		want(&bluetoothModule{}, "headset")
		want(&bluetoothModule{path: "/c"}, "mouse")
	}
	m := &bluetoothModule{path: "/c"}
	dev("/c", "mouse", false)
	want(m, "headset")
	dev("/d", "headset", false)
	want(m, "")

	if err := m.read(objects{}); err == nil {
		t.Error("no adapter must be an error")
	}
}
