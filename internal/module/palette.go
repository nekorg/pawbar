// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import "go.rockorager.dev/vaxis"

// kitty's defaults
const stockFg = 0xdddddd

var stockColors = [16]uint32{
	0x000000, 0xcc0403, 0x19cb00, 0xcecb00, 0x0d73cc, 0xcb1ed1, 0x0dcdcd, 0xdddddd,
	0x767676, 0xf2201f, 0x23fd00, 0xfffd00, 0x1a8fff, 0xfd28ff, 0x14ffff, 0xffffff,
}

// StockRGB is c in a kitty nobody themed, for when there is none to ask.
func StockRGB(c vaxis.Color) vaxis.Color {
	p := c.Params()
	switch {
	case len(p) == 3:
		return c
	case len(p) == 0:
		return vaxis.HexColor(stockFg)
	case p[0] < 16:
		return vaxis.HexColor(stockColors[p[0]])
	case p[0] >= 232:
		g := 8 + 10*(p[0]-232)
		return vaxis.RGBColor(g, g, g)
	}
	level := func(n uint8) uint8 {
		if n == 0 {
			return 0
		}
		return 55 + 40*n
	}
	n := p[0] - 16
	return vaxis.RGBColor(level(n/36), level(n/6%6), level(n%6))
}
