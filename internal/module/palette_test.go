// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"testing"

	"go.rockorager.dev/vaxis"
)

func TestStockRGB(t *testing.T) {
	for c, want := range map[vaxis.Color]uint32{
		0:                        0xdddddd,
		vaxis.HexColor(0x123456): 0x123456,
		vaxis.IndexColor(9):      0xf2201f,
		vaxis.IndexColor(16):     0x000000,
		vaxis.IndexColor(110):    0x87afd7,
		vaxis.IndexColor(231):    0xffffff,
		vaxis.IndexColor(232):    0x080808,
		vaxis.IndexColor(255):    0xeeeeee,
	} {
		if got := StockRGB(c); got != vaxis.HexColor(want) {
			t.Errorf("%v: got %v, want #%06x", c.Params(), got.Params(), want)
		}
	}
}
