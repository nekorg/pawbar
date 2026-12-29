// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

func TestFitElidePosition(t *testing.T) {
	t.Parallel()
	cases := []struct {
		elide module.Elide
		width int
		want  string
	}{
		{module.ElideEnd, 10, "[abcdefg…]"},
		{module.ElideStart, 10, "[…tuvwxyz]"},
		{module.ElideMiddle, 10, "[abcd…xyz]"},
		{module.ElideMiddle, 9, "[abc…xyz]"},
	}
	for _, c := range cases {
		runs := setupFit(t, c.width, 3, []module.Segment{
			{Content: module.Text{S: "["}},
			{Content: module.Text{S: "abcdefghijklmnopqrstuvwxyz", Shrink: 1, Elide: c.elide}},
			{Content: module.Text{S: "]"}},
		})
		// the rigid brackets survive, only the elastic run gives way
		if got := runsText(runs); got != c.want {
			t.Errorf("%v at %d: got %q want %q", c.elide, c.width, got, c.want)
		}
		if w := runsWidth(runs); w != c.width {
			t.Errorf("%v: laid out %d columns, want %d", c.elide, w, c.width)
		}
	}
}
