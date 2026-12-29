// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package powerprofiles

import (
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestAvailable(t *testing.T) {
	entry := func(name string) map[string]dbus.Variant {
		return map[string]dbus.Variant{"Profile": dbus.MakeVariant(name)}
	}
	got := available(dbus.MakeVariant([]map[string]dbus.Variant{entry("power-saver"), entry("balanced")}))
	if !slices.Equal(got, []string{"balanced", "power-saver"}) {
		t.Errorf("without performance: %v", got)
	}
	if got := available(dbus.Variant{}); len(got) != 3 {
		t.Errorf("unknown: %v, want all three", got)
	}
}
