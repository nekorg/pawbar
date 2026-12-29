// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package layout

import (
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

var (
	red   = vaxis.RGBColor(255, 0, 0)
	green = vaxis.RGBColor(0, 255, 0)
	blue  = vaxis.RGBColor(0, 0, 255)
	ink   = vaxis.RGBColor(9, 9, 9)
	prev  = module.PrevColor
	next  = module.NextColor
)

func styled(s string, fg, bg vaxis.Color) []module.Segment {
	seg := module.Txt(s)
	seg.Style = vaxis.Style{Foreground: fg, Background: bg}
	return []module.Segment{seg}
}

// neighborLayout puts segs on the left, one slot each, under groups
func neighborLayout(t *testing.T, settings config.BarSettings, gap config.Join, groups []*config.Group, paths [][]int, segs ...[]module.Segment) *Layout {
	t.Helper()
	settings.Overflow.Priority = []string{"left", "middle", "right"}
	lay := New(nil, nil, 30, settings, gap)
	n := len(segs)
	lay.SetSlotCounts(n, 0, 0)
	lay.SetJoinSlots(nil, nil, nil)
	lay.SetSlotPriorities(make([]int, n), nil, nil)
	if paths == nil {
		paths = make([][]int, n)
	}
	lay.SetGroups(groups, [3][][]int{paths})
	for i, s := range segs {
		lay.SetSnapshot(0, i, [][]module.Segment{s})
	}
	lay.layout()
	return lay
}

func colAt(t *testing.T, lay *Layout, col int) vaxis.Style {
	t.Helper()
	return lay.state[0][col].c.Style
}

func TestNeighborSkipsAutoGaps(t *testing.T) {
	lay := neighborLayout(t, config.BarSettings{}, testGap(" "), nil, nil,
		styled("A", ink, red), styled(">", prev, next), styled("B", ink, green))
	if got := rowString(lay, 5); got != "A > B" {
		t.Fatalf("row %q", got)
	}
	if st := colAt(t, lay, 2); st.Foreground != red || st.Background != green {
		t.Errorf("separator fg %v bg %v, want red on green", st.Foreground, st.Background)
	}
}

func TestNeighborGroupIsOneUnit(t *testing.T) {
	g := &config.Group{
		ID: 1, Side: 0, FirstSlot: 2, LastSlot: 4,
		Style:   vaxis.Style{Background: blue},
		Padding: module.Box{Left: module.Length{Value: 1}, Right: module.Length{Value: 1}},
	}
	// A > [ <B C ] >
	lay := neighborLayout(t, config.BarSettings{}, config.Join{}, []*config.Group{g}, [][]int{nil, nil, {1}, {1}, nil},
		styled("A", ink, red), styled(">", prev, next),
		styled("<", prev, blue), styled("C", ink, green), styled(">", prev, 0))
	if got := rowString(lay, 7); got != "A> <C >" {
		t.Fatalf("row %q", got)
	}
	if st := colAt(t, lay, 1); st.Foreground != red || st.Background != blue {
		t.Errorf("into a padded group: fg %v bg %v, want red on blue (its padding)", st.Foreground, st.Background)
	}
	// the first child looks past its own group's padding, out to the
	// separator, whose bg is itself @next
	if st := colAt(t, lay, 3); st.Foreground != blue {
		t.Errorf("first child: fg %v, want the separator's settled bg, blue", st.Foreground)
	}
	if st := colAt(t, lay, 6); st.Foreground != blue {
		t.Errorf("after the group: fg %v, want its padding blue", st.Foreground)
	}
}

func TestNeighborGroupEdgeChildWithoutPadding(t *testing.T) {
	g := &config.Group{ID: 1, Side: 0, FirstSlot: 1, LastSlot: 3}
	lay := neighborLayout(t, config.BarSettings{}, config.Join{}, []*config.Group{g}, [][]int{nil, {1}, {1}},
		styled(">", prev, next), styled("B", ink, green), styled("C", ink, red))
	if st := colAt(t, lay, 0); st.Background != green {
		t.Errorf("bg %v, want the group's first child, green", st.Background)
	}
}

func TestNeighborEdgeFallbacks(t *testing.T) {
	// nothing before it: a bg is the default, an fg falls to bar.bg
	lay := neighborLayout(t, config.BarSettings{Bg: "#0000ff"}, config.Join{}, nil, nil,
		styled(">", prev, prev), styled("A", ink, red))
	if st := colAt(t, lay, 0); st.Background != 0 || st.Foreground != blue {
		t.Errorf("with bar.bg: fg %v bg %v, want blue on default", st.Foreground, st.Background)
	}
	// no bar.bg either: the fg takes the cell's own bg and vanishes
	lay = neighborLayout(t, config.BarSettings{}, config.Join{}, nil, nil,
		styled("A", ink, red), styled(">", next, green))
	if st := colAt(t, lay, 1); st.Foreground != green {
		t.Errorf("without bar.bg: fg %v, want its own green", st.Foreground)
	}
	lay = neighborLayout(t, config.BarSettings{Bg: "transparent"}, config.Join{}, nil, nil,
		styled("A", ink, red), styled(">", next, green))
	if st := colAt(t, lay, 1); st.Foreground != green {
		t.Errorf("transparent bar: fg %v, want its own green", st.Foreground)
	}
}

func TestNeighborAutoGapStyled(t *testing.T) {
	gap := config.Join{Sep: []config.SepPiece{{Text: ">", Style: vaxis.Style{Foreground: prev, Background: next}}}}
	lay := neighborLayout(t, config.BarSettings{}, gap, nil, nil,
		styled("A", ink, red), styled("B", ink, green), styled("C", ink, blue))
	if got := rowString(lay, 5); got != "A>B>C" {
		t.Fatalf("row %q", got)
	}
	for _, c := range []struct {
		col    int
		fg, bg vaxis.Color
	}{{1, red, green}, {3, green, blue}} {
		if st := colAt(t, lay, c.col); st.Foreground != c.fg || st.Background != c.bg {
			t.Errorf("gap at %d: fg %v bg %v", c.col, st.Foreground, st.Background)
		}
	}
}

func TestNeighborCircle(t *testing.T) {
	lay := neighborLayout(t, config.BarSettings{}, config.Join{}, nil, nil,
		styled("a", ink, next), styled("b", ink, prev))
	if a, b := colAt(t, lay, 0), colAt(t, lay, 1); a.Background != 0 || b.Background != 0 {
		t.Errorf("a circle should settle to the default: %v %v", a.Background, b.Background)
	}
}
