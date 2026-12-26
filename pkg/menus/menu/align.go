// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menu

import (
	"fmt"
	"slices"
	"strings"
)

// AlignTo is what a menu lines up with.
type AlignTo int8

const (
	ToPointer AlignTo = iota + 1
	ToModule
	ToBar
)

// AlignEdge is which end of the menu meets the same end of that. On a bar at
// the left or right of the screen, start is the top.
type AlignEdge int8

const (
	AlignStart AlignEdge = iota + 1
	AlignCenter
	AlignEnd
)

// Align places a menu along the bar. The zero Align is unset.
type Align struct {
	To   AlignTo
	Edge AlignEdge
}

var (
	alignTos   = []string{"pointer", "module", "bar"}
	alignEdges = []string{"start", "center", "end"}
)

// ParseAlign reads "module center" and the like.
func ParseAlign(s string) (Align, error) {
	if w := strings.Fields(s); len(w) == 2 {
		to, edge := slices.Index(alignTos, w[0]), slices.Index(alignEdges, w[1])
		if to >= 0 && edge >= 0 {
			return Align{AlignTo(to + 1), AlignEdge(edge + 1)}, nil
		}
	}
	return Align{}, fmt.Errorf("bad align %q, want pointer, module or bar, then start, center or end (\"module center\")", s)
}

func (a Align) String() string {
	if a.To < ToPointer || a.To > ToBar || a.Edge < AlignStart || a.Edge > AlignEnd {
		return ""
	}
	return alignTos[a.To-1] + " " + alignEdges[a.Edge-1]
}
