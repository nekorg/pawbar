// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package tui

import (
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

func TestGroupPaddingGapAndEmptyCollapse(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, ShrinkMin: 3}, Layout: config.LayoutSettings{Gap: "|"}}
	lay := New(nil, nil, 40, settings, vaxis.Style{})
	lay.SetSlotCounts(4, 0, 0)
	lay.SetSpacerSlots([]bool{false, false, false, false}, nil, nil)
	lay.SetSlotPriorities([]int{0, 0, 0, 0}, nil, nil)

	g1 := &config.Group{
		ID: 1, Side: 0, FirstSlot: 0, LastSlot: 2,
		HasGap: true, Gap: ":",
		Padding: module.Padding{Left: module.PadSide{Value: 1}, Right: module.PadSide{Value: 1}},
	}
	// g2 wraps slots 2..4, empty in first render to verify auto-collapse
	g2 := &config.Group{
		ID: 2, Side: 0, FirstSlot: 2, LastSlot: 4,
		Padding: module.Padding{Left: module.PadSide{Value: 2}, Right: module.PadSide{Value: 2}},
	}
	lay.SetGroups([]*config.Group{g1, g2}, [3][][]int{
		{{1}, {1}, {2}, {2}},
	})

	lay.SetSnapshot(0, 0, [][]module.Segment{{module.Txt("A")}})
	lay.SetSnapshot(0, 1, [][]module.Segment{{module.Txt("B")}})
	lay.layout()

	// expected: " A:B " (5 columns); g2 collapses to 0 columns
	got := rowString(lay, 10)
	if got[:5] != " A:B " || got[5:] != "     " {
		t.Fatalf("row = %q, want %q", got, " A:B      ")
	}
	spans := lay.GroupSpans(10)
	if len(spans) != 1 || spans[0].ID != 1 || spans[0].C0 != 0 || spans[0].C1 != 5 {
		t.Fatalf("spans = %+v, want only group 1 [0,5)", spans)
	}
	if lay.GroupAt(0) != 1 || lay.GroupAt(2) != 1 || lay.GroupAt(4) != 1 || lay.GroupAt(5) != 0 {
		t.Fatalf("GroupAt = [%d %d %d %d]", lay.GroupAt(0), lay.GroupAt(2), lay.GroupAt(4), lay.GroupAt(5))
	}

	// populate slot 2 -> g2 appears with bar.gap "|" between g1 and g2
	lay.SetSnapshot(0, 2, [][]module.Segment{{module.Txt("C")}})
	lay.layout()
	got2 := rowString(lay, 12)
	if got2[:11] != " A:B |  C  " {
		t.Fatalf("row2 = %q, want %q", got2, " A:B |  C   ")
	}
	spans2 := lay.GroupSpans(10)
	if len(spans2) != 2 || spans2[1].ID != 2 || spans2[1].C0 != 6 || spans2[1].C1 != 11 {
		t.Fatalf("spans2 = %+v", spans2)
	}
}

func TestDrawerCollapseAndExpand(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, ShrinkMin: 3}, Layout: config.LayoutSettings{Gap: " "}}
	lay := New(nil, nil, 30, settings, vaxis.Style{})
	lay.SetSlotCounts(3, 0, 0)
	lay.SetSpacerSlots([]bool{false, false, false}, nil, nil)
	lay.SetSlotPriorities([]int{0, 0, 0}, nil, nil)

	gd := &config.Group{
		ID: 1, Side: 0, FirstSlot: 0, LastSlot: 3,
		HasGap: true, Gap: " ",
		Drawer:      &config.DrawerConfig{Reveal: "hover", Leader: "last"},
		LeaderFirst: 2, LeaderLast: 3,
	}
	lay.SetGroups([]*config.Group{gd}, [3][][]int{{{1}, {1}, {1}}})
	lay.SetSnapshot(0, 0, [][]module.Segment{{module.Txt("X")}})
	lay.SetSnapshot(0, 1, [][]module.Segment{{module.Txt("Y")}})
	lay.SetSnapshot(0, 2, [][]module.Segment{{module.Txt("L")}})

	lay.layout()
	if got := rowString(lay, 6); got != "L     " {
		t.Fatalf("collapsed drawer = %q, want %q", got, "L     ")
	}

	if !lay.SetDrawerOpen(1, true) {
		t.Fatal("expected SetDrawerOpen to report change")
	}
	lay.layout()
	if got := rowString(lay, 6); got != "X Y L " {
		t.Fatalf("expanded drawer = %q, want %q", got, "X Y L ")
	}
}

func TestActiveAndHoverSpanPx(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{Priority: []string{"right", "left", "middle"}, ShrinkMin: 3}}
	lay := New(nil, nil, 30, settings, vaxis.Style{})
	lay.SetSlotCounts(1, 0, 0)
	lay.SetSpacerSlots([]bool{false}, nil, nil)
	lay.SetSlotPriorities([]int{0}, nil, nil)

	g := &config.Group{ID: 1, Side: 0, FirstSlot: 0, LastSlot: 1}
	lay.SetGroups([]*config.Group{g}, [3][][]int{{{1}}})

	lay.SetSnapshot(0, 0, [][]module.Segment{{
		{Region: "1", Content: module.Text{S: " 1 "}},
		{Region: "2", Active: true, Content: module.Text{S: " 2 "}},
		{Region: "3", Content: module.Text{S: " 3 "}},
	}})
	lay.layout()

	ax0, ax1, ok := lay.ActiveSpanPx(0, 0, 10)
	if !ok || ax0 != 30 || ax1 != 60 {
		t.Fatalf("ActiveSpanPx = (%d, %d, %v), want (30, 60, true)", ax0, ax1, ok)
	}
	gx0, gx1, ok := lay.GroupActiveSpanPx(1, 10)
	if !ok || gx0 != 30 || gx1 != 60 {
		t.Fatalf("GroupActiveSpanPx = (%d, %d, %v), want (30, 60, true)", gx0, gx1, ok)
	}
	hx0, hx1, ok := lay.GroupHoverSpanPx(1, Hit{Side: 0, Index: 0, Region: "3", Group: 1}, true, 10)
	if !ok || hx0 != 60 || hx1 != 90 {
		t.Fatalf("GroupHoverSpanPx = (%d, %d, %v), want (60, 90, true)", hx0, hx1, ok)
	}
}

func rowString(lay *Layout, n int) string {
	out := make([]byte, 0, n)
	for i := range n {
		g := lay.state[0][i].c.Character.Grapheme
		if g == "" {
			g = " "
		}
		out = append(out, g...)
	}
	return string(out)
}
