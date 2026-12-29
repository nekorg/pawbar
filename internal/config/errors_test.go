// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import "testing"

func TestEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"clock", "clock", 0},
		{"", "ws", 2},
		{"clok", "clock", 1},
		{"clocks", "clock", 1},
		{"cluck", "clock", 1},
		{"clokc", "clock", 1},
		{"lcokc", "clock", 2},
		{"sw", "ws", 1},
		{"kitten", "sitting", 3},
	} {
		for _, p := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			if got := editDistance(p[0], p[1]); got != c.want {
				t.Errorf("%q to %q: %d, want %d", p[0], p[1], got, c.want)
			}
		}
	}
}

func TestDidYouMeanSwap(t *testing.T) {
	// a swap is closer than the two edits "ws" needs from "ab"
	if got := didYouMean("sw", []string{"ab", "ws"}); got != `did you mean "ws"?` {
		t.Error(got)
	}
}
