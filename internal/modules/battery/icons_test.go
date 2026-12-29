// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package battery

import (
	"testing"

	"github.com/nekorg/pawbar/internal/config"
)

func TestIconsPerState(t *testing.T) {
	f, issues := config.Load([]byte("right: [{battery: {icons: [a, b], states: {charging: {fg: red}}}}]\n"), "t.yaml")
	bar, ci := config.Compile(f)
	if err := append(issues, ci...).Err(); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]int{"": 2, "charging": 11, "charged": 1} {
		var on []string
		if state != "" {
			on = []string{state}
		}
		o, err := bar.Right[0].Table.ResolveOptions(on)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(o.(*Options).Icons); got != want {
			t.Errorf("%q has %d icons, want %d", state, got, want)
		}
	}
}
