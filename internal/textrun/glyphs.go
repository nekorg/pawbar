// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package textrun

import (
	"image"

	"github.com/nekorg/pawbar/internal/fontlib"
)

const (
	glyphLimit = 2048
	maskBudget = 2 << 20
)

type glyphKey struct {
	face       *fontlib.Face
	gid        uint32
	em, dx, dy float64
}

type glyphMask struct {
	id     uint64
	mask   *image.Alpha
	offset image.Point
}

// the fontset lock covers lookup, rendering and eviction.
type glyphCache struct {
	next        uint64
	entries     map[glyphKey]glyphMask
	fifo        []glyphKey
	head, bytes int
}

func (c *glyphCache) put(k glyphKey, g glyphMask) {
	n := len(g.mask.Pix)
	if n > maskBudget {
		return
	}
	if c.entries == nil {
		c.entries = make(map[glyphKey]glyphMask)
	}
	for len(c.entries) >= glyphLimit || c.bytes+n > maskBudget {
		key := c.fifo[c.head]
		c.bytes -= len(c.entries[key].mask.Pix)
		delete(c.entries, key)
		c.head++
	}
	if c.head >= glyphLimit {
		c.fifo = c.fifo[:copy(c.fifo, c.fifo[c.head:])]
		c.head = 0
	}
	c.fifo = append(c.fifo, k)
	c.entries[k] = g
	c.bytes += n
}
