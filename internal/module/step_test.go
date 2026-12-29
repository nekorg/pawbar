// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import "testing"

func TestStepIn(t *testing.T) {
	wrap := VerbArgs{Args: []string{"wrap"}}
	for _, s := range []struct {
		a                 VerbArgs
		cur, n, dir, want int
	}{
		{VerbArgs{}, 0, 3, 1, 1},
		{VerbArgs{}, 2, 3, 1, 2},
		{VerbArgs{}, 0, 3, -1, 0},
		{wrap, 2, 3, 1, 0},
		{wrap, 0, 3, -1, 2},
		{VerbArgs{}, -1, 3, 1, 0},
		{VerbArgs{}, -1, 3, -1, 2},
		{wrap, 0, 1, 1, 0},
		{wrap, -1, 0, 1, -1},
	} {
		if got, err := StepIn(s.a, s.cur, s.n, s.dir); err != nil || got != s.want {
			t.Errorf("StepIn(%v, %d, %d, %d) = %d, %v, want %d", s.a.Args, s.cur, s.n, s.dir, got, err, s.want)
		}
	}
	if _, err := StepIn(VerbArgs{Args: []string{"wrapp"}}, 0, 3, 1); err == nil {
		t.Error("wrapp was accepted")
	}
}
