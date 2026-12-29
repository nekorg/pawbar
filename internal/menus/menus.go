// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package menus is pawbar's menu framework. It owns everything a menu
// needs besides its content: the kitty panel boilerplate, screen-edge
// clamping, one-menu-at-a-time and toggle-on-reclick semantics,
// close-on-focus-loss, and Esc handling.
//
// Each bar has a [Menus]; modules reach theirs as ctx.Menus(), typed by
// package menu. Two kinds of menu:
//
//   - a custom TUI (an [AppFunc] registered with [Register]) for menus
//     that draw themselves, like the calendar;
//   - a declarative item list with actions, toggles and submenus, which
//     most menus want.
//
// The panels come from a desktop-wide [Pool] of warm spares, and the
// [Catchers] close a menu on a click anywhere else.
package menus

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/monitor"
)

// Link is a bar's line to what every bar shares: the panel pool and the
// other bars.
type Link interface {
	// Acquire hands out a warm panel on this bar's output.
	Acquire() (*Conn, error)
	// Pointer reports the pointer entering or leaving this bar.
	Pointer(on bool)
	// Menu reports whether this bar has a menu up, and whether a click
	// outside it has to be caught to close it.
	Menu(on, catch bool)
	// Dismiss tells the other bars this one was clicked.
	Dismiss()
}

// Menus is one bar's menus: at most one menu tree and one tooltip at a
// time, placed against this bar.
type Menus struct {
	link Link
	mon  *monitor.Tracker

	mu           sync.Mutex
	current      *tree
	lastClosed   owner
	lastClosedAt time.Time
	// pressed is the menu that was open when a click on the bar began
	pressed *tree
	// over is the menu owner the pointer is on, nil for none
	over any
	// switching lets a hovered module take over a menu that stays open
	switching bool
	// alignClick and alignHover are bar.menus.align
	alignClick, alignHover menu.Align

	// syncMu makes reading the menu state and reporting it one step, so two
	// racing reports cannot leave a stale state as the last word
	syncMu          sync.Mutex
	menuOn, catchOn bool

	themeMu sync.RWMutex
	theme   wire.MenuTheme
	// also under themeMu
	marginMenu, marginTip module.Length

	geoMu sync.Mutex
	geo   barGeometry

	pointerOn atomic.Bool
	disabled  atomic.Bool
	tt        tooltipMgr
}

// Disable turns menus off for good; opening one does nothing. tooltips are
// not menus and keep working.
func (m *Menus) Disable() { m.disabled.Store(true) }

// New makes a bar's menus. mon is the bar's monitor, which menus are
// clamped to.
func New(link Link, mon *monitor.Tracker) *Menus {
	m := &Menus{link: link, mon: mon}
	m.tt.m = m
	return m
}

// For is the menu opener of one module instance. owner tells instances
// apart for toggling; spawn runs blocking work off the module goroutine.
func (m *Menus) For(owner any, spawn func(func())) menu.Menus {
	return opener{m: m, owner: owner, spawn: spawn}
}

// PointerPresent reports the pointer entering or leaving this bar. Spares
// live on the output the pointer is on: there is one cursor, so that is the
// only bar whose menus can be opened next.
func (m *Menus) PointerPresent(on bool) {
	if m.pointerOn.Swap(on) != on {
		m.link.Pointer(on)
	}
}

// BarPressed handles a button press anywhere on the bar. To an open menu
// that is a click outside it, here and on every other bar. held says the
// press landed on something that takes the click: that may open a menu, which
// then gets this one's panel, so closing waits for BarClicked.
func (m *Menus) BarPressed(held bool) {
	m.link.Dismiss()
	m.mu.Lock()
	m.pressed = nil
	// a hovered menu goes when the pointer does, whatever gets clicked
	if held && m.current != nil && m.current.staysOpen() {
		m.pressed = m.current
	}
	m.mu.Unlock()
	if !held {
		go m.Dismiss()
	}
}

// BarClicked follows a held BarPressed once the click has run, or came to
// nothing. The menu goes unless another one takes its panel soon.
func (m *Menus) BarClicked() {
	m.mu.Lock()
	t := m.pressed
	m.pressed = nil
	m.mu.Unlock()
	if t == nil {
		return
	}
	time.AfterFunc(claimGrace, func() {
		m.mu.Lock()
		still := m.current == t
		m.mu.Unlock()
		if still && t.dismissable() {
			t.close()
		}
	})
}

// Dismiss closes this bar's menu if outside clicks may close it.
func (m *Menus) Dismiss() {
	m.mu.Lock()
	t := m.current
	m.mu.Unlock()
	if t != nil && t.dismissable() {
		t.close()
	}
}

// HasOpenMenu reports whether an interactive menu is open.
func (m *Menus) HasOpenMenu() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current != nil
}

// Close takes down whatever menu and tooltip are up, for a bar going away.
func (m *Menus) Close() {
	m.mu.Lock()
	t := m.current
	m.current = nil
	m.mu.Unlock()
	if t != nil {
		t.close()
	}
	m.CloseTooltip()
}

type opener struct {
	m     *Menus
	owner any
	spawn func(func())
}

func (o opener) Open(at menu.Anchor, s menu.Spec) error {
	o.spawn(func() { o.m.openAndWait(owner{id: o.owner, key: s.Key}, at, s) })
	return nil
}

func (o opener) OpenList(at menu.Anchor, l *menu.List) error {
	o.spawn(func() {
		h, err := o.m.openList(owner{id: o.owner, key: l.Key}, at, l)
		if err != nil {
			logging.Log.Error().Msgf("menus: opening list: %v", err)
			return
		}
		if h != nil {
			<-h.Done()
		}
	})
	return nil
}

func (o opener) OpenListH(at menu.Anchor, l *menu.List) (menu.ListHandle, error) {
	h, err := o.m.openList(owner{id: o.owner, key: l.Key}, at, l)
	if h == nil {
		// a typed nil would not compare equal to nil
		return nil, err
	}
	return h, err
}

// openAndWait drives one custom menu's lifetime; it blocks until the menu
// is gone, so callers run it off the module goroutine.
func (m *Menus) openAndWait(o owner, at menu.Anchor, spec menu.Spec) {
	t := m.currentTheme()
	w, ht := spec.Width+t.Pad.X(), spec.Height+t.Pad.Y()
	if most := m.screenCells(); most > 0 {
		w = min(w, most)
	}
	h, err := m.openRoot(o, spec.Name, at, w, ht, !spec.NoAutoClose)
	if err != nil {
		logging.Log.Error().Msgf("menus: opening %q: %v", spec.Name, err)
		return
	}
	if h == nil {
		return // toggled closed
	}
	<-h.Done()
}

var errGone = errors.New("menus: the panel is gone")

// Conn is a bar's grip on one panel for as long as it shows something: the
// two directions of the wire, and the way to hand the panel back.
type Conn struct {
	in   chan<- wire.Msg
	out  <-chan wire.Msg
	gone <-chan struct{}

	release func(warm bool)
	once    sync.Once
}

// Send delivers a message to the panel. It blocks while the panel's queue
// is full and fails once the panel is gone.
func (c *Conn) Send(m wire.Msg) error {
	select {
	case <-c.gone:
		return errGone
	default:
	}
	select {
	case c.in <- m:
		return nil
	case <-c.gone:
		return errGone
	}
}

// Release hands the panel back. warm says it parked itself and can be
// reused; without it the pool closes it. Only the first call counts.
func (c *Conn) Release(warm bool) {
	c.once.Do(func() { c.release(warm) })
}
