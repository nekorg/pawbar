// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"github.com/nekorg/pawbar/internal/module"
)

// leaveGrace is how long the pointer may be off a hovered menu and its
// module before the menu closes.
const leaveGrace = 300 * time.Millisecond

// SetSwitchOnHover sets whether hovering another module moves a menu that
// was clicked open to it.
func (m *Menus) SetSwitchOnHover(on bool) {
	m.mu.Lock()
	m.switching = on
	m.mu.Unlock()
}

// SetAlign sets where menus go whose anchor doesn't say.
func (m *Menus) SetAlign(click, hover menu.Align) {
	m.mu.Lock()
	m.alignClick, m.alignHover = click, hover
	m.mu.Unlock()
}

// SetMargin sets how far menus and tooltips stay off the monitor's edges at
// the two ends of the bar.
func (m *Menus) SetMargin(menus, tooltips module.Length) {
	m.themeMu.Lock()
	m.marginMenu, m.marginTip = menus, tooltips
	m.themeMu.Unlock()
}

// PointerOn says which menu owner on the bar the pointer is on, nil for none.
func (m *Menus) PointerOn(owner any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.over = owner
	if t := m.current; t != nil {
		t.setOver(owner != nil && t.owner.id == owner)
	}
}

// Up is who owns the open menu, nil for nobody, and whether it stays open
// without the pointer.
func (m *Menus) Up() (owner any, stays bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil || m.current.gone() {
		return nil, false
	}
	return m.current.owner.id, m.current.staysOpen()
}

func (t *tree) staysOpen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stays
}

func (t *tree) gone() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

// keepOpen turns a hovered menu into one like a click opens: it stays, has
// the keyboard and closes on a click elsewhere.
func (t *tree) keepOpen() {
	t.mu.Lock()
	if t.closed || t.stays {
		t.mu.Unlock()
		return
	}
	t.stays = true
	t.settle()
	t.suppressUntil = time.Now().Add(spawnFocusGrace)
	panels := append([]*Handle(nil), t.panels...)
	t.mu.Unlock()
	for _, h := range panels {
		_ = h.Send(wire.Msg{Type: wire.MsgFocus})
	}
	t.m.syncMenu()
}

func (t *tree) setOver(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.over = on
	t.settle()
}

func (t *tree) setInside(h *Handle, on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if on {
		t.inside[h] = true
	} else {
		delete(t.inside, h)
	}
	t.settle()
}

// forgetPointer drops closed panels, which will not report the pointer
// leaving. The caller holds t.mu.
func (t *tree) forgetPointer(hs ...*Handle) {
	for _, h := range hs {
		delete(t.inside, h)
	}
	t.settle()
}

// away is whether nothing holds the menu open. The caller holds t.mu.
func (t *tree) away() bool {
	return t.autoClose && !t.closed && !t.stays && !t.over && len(t.inside) == 0
}

// settle starts or stops the countdown to closing. The caller holds t.mu.
func (t *tree) settle() {
	if !t.away() {
		if t.leaveTimer != nil {
			t.leaveTimer.Stop()
			t.leaveTimer = nil
		}
		return
	}
	if t.leaveTimer == nil {
		t.leaveTimer = time.AfterFunc(leaveGrace, t.leaveTimeout)
	}
}

func (t *tree) leaveTimeout() {
	t.mu.Lock()
	away := t.away()
	t.mu.Unlock()
	if !away {
		return
	}
	logging.Log.Debug().Msg("menus: pointer left the hovered menu, closing")
	t.close()
}
