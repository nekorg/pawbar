// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package tui

import (
	"slices"

	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

func isNeighbor(c vaxis.Color) bool {
	return c == module.PrevColor || c == module.NextColor
}

func neighborDir(c vaxis.Color) int {
	if c == module.PrevColor {
		return -1
	}
	return 1
}

// resolveNeighbors fills in @prev and @next on one row of a side: the bg
// of the nearest thing before or after a cell's own module, gap or group
// padding. Gaps are looked past, and so is the padding of the groups the
// cell sits in, so a group's first child sees what is outside the group.
func (lay *Layout) resolveNeighbors(row []cell) {
	if !slices.ContainsFunc(row, func(c cell) bool {
		return isNeighbor(c.c.Style.Foreground) || isNeighbor(c.c.Style.Background)
	}) {
		return
	}
	// a bg can point at a bg that points further, so settle them until
	// nothing moves; what is left points in a circle and gets the default
	for moved := true; moved; {
		moved = false
		for i := range row {
			bg := row[i].c.Style.Background
			if !isNeighbor(bg) {
				continue
			}
			if col := neighborBg(row, i, neighborDir(bg)); !isNeighbor(col) {
				row[i].c.Style.Background = col
				moved = true
			}
		}
	}
	for i := range row {
		st := &row[i].c.Style
		if isNeighbor(st.Background) {
			st.Background = 0
		}
		if !isNeighbor(st.Foreground) {
			continue
		}
		// an fg can't be "the background": take bar.bg, else vanish into
		// the cell's own bg
		col := neighborBg(row, i, neighborDir(st.Foreground))
		if col == 0 {
			col = lay.barBg
		}
		if col == 0 {
			col = st.Background
		}
		st.Foreground = col
	}
}

// neighborBg walks from row[i] in dir past its own unit and returns the bg
// of the first cell that belongs to something else, 0 when there is none.
func neighborBg(row []cell, i, dir int) vaxis.Color {
	x := row[i]
	ancestors := x.groups
	own := func(c cell) bool {
		return c.hasMod && c.hit.Side == x.hit.Side && c.hit.Index == x.hit.Index
	}
	if !x.hasMod && !x.gap {
		// group padding: the unit is the whole group
		gid := x.hit.Group
		ancestors = x.groups[:max(len(x.groups)-1, 0)]
		own = func(c cell) bool { return slices.Contains(c.groups, gid) }
	} else if x.gap {
		own = func(c cell) bool { return false }
	}
	for j := i + dir; j >= 0 && j < len(row); j += dir {
		c := row[j]
		if c.gap || own(c) {
			continue
		}
		if !c.hasMod && slices.Contains(ancestors, c.hit.Group) {
			continue
		}
		return c.c.Style.Background
	}
	return 0
}
