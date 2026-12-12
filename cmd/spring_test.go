// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/tui"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

func TestSpringPoolConvergenceAndRedirection(t *testing.T) {
	var sp springPool
	sp.configure(260, 0) // critically damped default
	k := springKey{side: 0, idx: 0}
	t0 := time.Now()

	// first appearance snaps immediately
	r, has, moving := sp.step(k, [4]int{10, 0, 50, 32}, true, false, t0)
	if !has || moving || r != [4]int{10, 0, 50, 32} {
		t.Fatalf("initial = (%v, %v, %v)", r, has, moving)
	}

	// move target right -> begins smoothly advancing
	t1 := t0.Add(16 * time.Millisecond)
	r1, has, moving := sp.step(k, [4]int{110, 0, 150, 32}, true, false, t1)
	if !has || !moving || r1[0] <= 10 || r1[0] >= 110 {
		t.Fatalf("mid-flight = (%v, %v, %v)", r1, has, moving)
	}

	// mid-flight redirection to a new target keeps advancing and settles cleanly
	cur := t1
	var last [4]int
	for range 80 {
		cur = cur.Add(16 * time.Millisecond)
		last, has, moving = sp.step(k, [4]int{200, 0, 260, 32}, true, false, cur)
		if !moving {
			break
		}
	}
	if !has || moving || last != [4]int{200, 0, 260, 32} {
		t.Fatalf("settled = (%v, %v, %v), want [200 0 260 32] settled", last, has, moving)
	}

	// holdLast keeps last rect when target disappears, clearing when holdLast=false
	held, has, moving := sp.step(k, [4]int{}, false, true, cur.Add(16*time.Millisecond))
	if !has || moving || held != [4]int{200, 0, 260, 32} {
		t.Fatalf("held = (%v, %v, %v)", held, has, moving)
	}
	cleared, has, moving := sp.step(k, [4]int{}, false, false, cur.Add(32*time.Millisecond))
	if has || moving || cleared != [4]int{} {
		t.Fatalf("cleared = (%v, %v, %v)", cleared, has, moving)
	}
}

func TestSpringPoolUnderdampedOvershoot(t *testing.T) {
	var sp springPool
	sp.configure(300, 10) // strongly underdamped -> tactile bounce
	k := springKey{groupID: 1}
	t0 := time.Now()
	sp.step(k, [4]int{0, 0, 40, 32}, true, false, t0)

	overshot := false
	cur := t0
	for range 60 {
		cur = cur.Add(16 * time.Millisecond)
		r, _, _ := sp.step(k, [4]int{100, 0, 140, 32}, true, false, cur)
		if r[0] > 100 {
			overshot = true
			break
		}
	}
	if !overshot {
		t.Fatal("expected underdamped spring to overshoot target before settling")
	}
}

func TestDrawerControllerHoverDelayAndClick(t *testing.T) {
	settings := config.BarSettings{Overflow: config.OverflowSettings{
		Priority:  []string{"right", "left", "middle"},
		ShrinkMin: 3,
	}}
	lay := tui.New(nil, nil, 30, settings, vaxis.Style{})
	lay.SetSlotCounts(4, 0, 0)
	lay.SetSpacerSlots([]bool{false, false, false, false}, nil, nil)
	lay.SetSlotPriorities([]int{0, 0, 0, 0}, nil, nil)

	gHover := &config.Group{
		ID: 1, Side: 0, FirstSlot: 0, LastSlot: 2,
		Drawer:      &config.DrawerConfig{Reveal: "hover", Leader: "first", HideDelay: module.Duration(200 * time.Millisecond)},
		LeaderFirst: 0, LeaderLast: 1,
	}
	gClick := &config.Group{
		ID: 2, Side: 0, FirstSlot: 2, LastSlot: 4,
		Drawer:      &config.DrawerConfig{Reveal: "click", Leader: "first", HideDelay: module.Duration(0)},
		LeaderFirst: 2, LeaderLast: 3,
	}
	bar := &config.Bar{Groups: []*config.Group{gHover, gClick}}
	lay.SetGroups(bar.Groups, [3][][]int{{{1}, {1}, {2}, {2}}})
	for i := range 4 {
		lay.SetSnapshot(0, i, [][]module.Segment{{module.Txt("M")}})
	}

	var dc drawerCtrl
	t0 := time.Now()
	if !dc.onHoverGroups([]int{1}, lay, bar, t0) || !lay.DrawerOpen(1) {
		t.Fatal("expected hover drawer to open")
	}
	// leaving schedules hide_delay rather than closing immediately
	if dc.onLeave(lay, bar, t0.Add(10*time.Millisecond)) || !lay.DrawerOpen(1) {
		t.Fatal("expected hover drawer to stay open during hide_delay")
	}
	if _, ok := dc.nextDeadline(); !ok {
		t.Fatal("expected pending hide deadline")
	}
	// re-entering cancels hide timer
	dc.onHoverGroups([]int{1}, lay, bar, t0.Add(100*time.Millisecond))
	if _, ok := dc.nextDeadline(); ok {
		t.Fatal("expected re-enter to cancel hide deadline")
	}
	// leave again and expire after 200ms
	dc.onLeave(lay, bar, t0.Add(150*time.Millisecond))
	if dc.expire(lay, t0.Add(300*time.Millisecond)) {
		t.Fatal("expired too early")
	}
	if !dc.expire(lay, t0.Add(360*time.Millisecond)) || lay.DrawerOpen(1) {
		t.Fatal("expected hover drawer to collapse after hide_delay")
	}

	// click-reveal drawer toggles on leader click
	if !dc.onClick(tui.Hit{Side: 0, Index: 2, Group: 2}, true, 2, lay, bar) || !lay.DrawerOpen(2) {
		t.Fatal("expected click drawer to open on leader click")
	}
	if !dc.onClick(tui.Hit{Side: 0, Index: 2, Group: 2}, true, 2, lay, bar) || lay.DrawerOpen(2) {
		t.Fatal("expected click drawer to close on second leader click")
	}
}
