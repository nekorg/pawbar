// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"slices"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/layout"
)

// drawerCtrl tracks hover-reveal drawer open/hide timers and click-reveal toggles.
type drawerCtrl struct {
	hideAt map[int]time.Time
}

func (d *drawerCtrl) reset() {
	d.hideAt = nil
}

// onHoverGroups updates hover-reveal drawers for the ancestor group stack under the pointer.
func (d *drawerCtrl) onHoverGroups(groups []int, lay *layout.Layout, bar *config.Bar, now time.Time) bool {
	changed := false
	for _, g := range bar.Groups {
		if g.Drawer == nil || g.Drawer.Reveal != "hover" {
			continue
		}
		if slices.Contains(groups, g.ID) {
			delete(d.hideAt, g.ID)
			if lay.SetDrawerOpen(g.ID, true) {
				changed = true
			}
			continue
		}
		if !lay.DrawerOpen(g.ID) {
			delete(d.hideAt, g.ID)
			continue
		}
		if g.Drawer.HideDelay.Go() <= 0 {
			delete(d.hideAt, g.ID)
			if lay.SetDrawerOpen(g.ID, false) {
				changed = true
			}
			continue
		}
		if d.hideAt == nil {
			d.hideAt = map[int]time.Time{}
		}
		if _, pending := d.hideAt[g.ID]; !pending {
			d.hideAt[g.ID] = now.Add(g.Drawer.HideDelay.Go())
		}
	}
	return changed
}

func (d *drawerCtrl) onLeave(lay *layout.Layout, bar *config.Bar, now time.Time) bool {
	return d.onHoverGroups(nil, lay, bar, now)
}

// onClick toggles any click-reveal drawer whose leader was clicked.
func (d *drawerCtrl) onClick(hit layout.Hit, ok bool, colGroup int, lay *layout.Layout, bar *config.Bar) bool {
	toggled := false
	gid := colGroup
	if gid == 0 && ok {
		gid = hit.Group
	}
	for _, id := range lay.GroupAncestors(gid) {
		g := bar.GroupByID(id)
		if g == nil || g.Drawer == nil || g.Drawer.Reveal != "click" {
			continue
		}
		onLeader := ok && hit.Side == g.Side && hit.Index >= g.LeaderFirst && hit.Index < g.LeaderLast
		onCollapsedPad := !ok && colGroup == g.ID && !lay.DrawerOpen(g.ID)
		if onLeader || onCollapsedPad {
			if lay.SetDrawerOpen(g.ID, !lay.DrawerOpen(g.ID)) {
				toggled = true
			}
		}
	}
	return toggled
}

// expire collapses hover drawers whose hide_delay has elapsed.
func (d *drawerCtrl) expire(lay *layout.Layout, now time.Time) bool {
	changed := false
	for id, at := range d.hideAt {
		if !now.Before(at) {
			delete(d.hideAt, id)
			if lay.SetDrawerOpen(id, false) {
				changed = true
			}
		}
	}
	return changed
}

// nextDeadline returns the earliest pending drawer collapse time.
func (d *drawerCtrl) nextDeadline() (time.Time, bool) {
	var earliest time.Time
	for _, at := range d.hideAt {
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	return earliest, !earliest.IsZero()
}
