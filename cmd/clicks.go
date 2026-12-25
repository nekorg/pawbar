// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import "time"

// clickTarget is what a press landed on: a slot's region, or a group when no
// slot under the pointer takes the button.
type clickTarget struct {
	slot   bool
	side   int
	idx    int
	region string
	group  int
}

// clickBinds is what the target has bound for a button.
type clickBinds struct {
	double, triple bool
}

func (b clickBinds) multi() bool { return b.double || b.triple }

// clickFire is a binding to run: key is the button, or double- or triple-
// with it.
type clickFire struct {
	target clickTarget
	key    string
	x, y   int
}

type clickDown struct {
	target clickTarget
	count  int
	multi  bool
	x, y   int
	at     time.Time
}

type clickWait struct {
	fire clickFire
	btn  string
	due  time.Time
}

// clicks turns presses and releases into bindings to run. A click fires on
// its release, and only if the release is on what was pressed. With double
// or triple bindings on the target, and the terminal counting clicks, a
// click waits out the double click interval from its press first, as
// Raymond Chen has it, and the next press of the series takes its place:
// a double fires on its press, or after the interval when a triple could
// still follow.
type clicks struct {
	interval time.Duration
	down     map[string]clickDown
	wait     *clickWait
}

// press notes a press. count is the terminal's click count, 0 when it does
// not count, which makes every click a single one.
func (c *clicks) press(btn string, count int, t clickTarget, binds clickBinds, x, y int, now time.Time) []clickFire {
	var out []clickFire
	if w := c.wait; w != nil && (w.btn != btn || w.fire.target != t || count < 2) {
		// a new series: whatever was waiting is done
		out = append(out, w.fire)
		c.wait = nil
	}
	multi := count > 0 && binds.multi()
	if c.down == nil {
		c.down = map[string]clickDown{}
	}
	c.down[btn] = clickDown{target: t, count: count, multi: multi, x: x, y: y, at: now}
	if !multi || count < 2 {
		return out
	}
	c.wait = nil
	f := clickFire{target: t, x: x, y: y}
	switch {
	case count == 2 && binds.triple:
		if binds.double {
			f.key = "double-" + btn
			c.wait = &clickWait{fire: f, btn: btn, due: now.Add(c.interval)}
		}
	case count == 2 && binds.double:
		f.key = "double-" + btn
		out = append(out, f)
	case count >= 3 && binds.triple:
		f.key = "triple-" + btn
		out = append(out, f)
	}
	return out
}

// release ends a press. t is what the pointer is over now; ok false when it
// is over nothing that takes the button.
func (c *clicks) release(btn string, t clickTarget, ok bool, now time.Time) []clickFire {
	d, had := c.down[btn]
	if !had {
		return nil
	}
	delete(c.down, btn)
	if !ok || t != d.target {
		return nil // dragged off: changed their mind
	}
	f := clickFire{target: d.target, key: btn, x: d.x, y: d.y}
	if !d.multi {
		return []clickFire{f}
	}
	if d.count != 1 {
		return nil // fired on its press
	}
	due := d.at.Add(c.interval)
	if !now.Before(due) {
		return []clickFire{f}
	}
	c.wait = &clickWait{fire: f, btn: btn, due: due}
	return nil
}

// due runs what waited long enough.
func (c *clicks) due(now time.Time) []clickFire {
	if c.wait == nil || now.Before(c.wait.due) {
		return nil
	}
	f := c.wait.fire
	c.wait = nil
	return []clickFire{f}
}

func (c *clicks) deadline() (time.Time, bool) {
	if c.wait == nil {
		return time.Time{}, false
	}
	return c.wait.due, true
}

// pending reports a click that has not run or been dropped yet.
func (c *clicks) pending() bool { return len(c.down) > 0 || c.wait != nil }

// reset forgets everything, for a config reload: targets are slot indexes.
func (c *clicks) reset() {
	c.down = nil
	c.wait = nil
}
