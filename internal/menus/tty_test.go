// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

func lendFor(t *testing.T, m *Menus, id int) *ttyHandle {
	t.Helper()
	h, err := opener{m: m, owner: id}.OpenTTY(menu.Anchor{}, TTYSpec{Width: 10, Height: 4})
	if err != nil || h == nil {
		t.Fatal(h, err)
	}
	return h.(*ttyHandle)
}

func TestLentPanelIsNeverPassedOn(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	list := openFor(t, m, 1)
	first := lendFor(t, m, 2)
	if list.conn == first.h.conn {
		t.Fatal("a program got the panel of an open menu")
	}
	next := openFor(t, m, 3)
	if next.conn == first.h.conn {
		t.Fatal("a menu got the panel a program drew in")
	}
	<-first.Done()
	waitFor(t, "both panels to go back", func() bool {
		acquired, kept, released, _ := l.state()
		return acquired == 3 && kept == 0 && len(released) == 2
	})
}

func TestLentMenuFollowsReportedFocusAndPointer(t *testing.T) {
	m := New(&panelLink{}, nil)
	h := lendFor(t, m, 1)
	h.h.tree.mu.Lock()
	h.h.tree.suppressUntil = time.Time{}
	h.h.tree.mu.Unlock()
	h.Focus(false) // never had it
	time.Sleep(focusGrace * 3 / 2)
	if !m.HasOpenMenu() {
		t.Fatal("closed for losing a keyboard it never had")
	}
	h.Focus(true)
	h.Focus(false)
	waitFor(t, "it to close", func() bool { return !m.HasOpenMenu() })

	m.PointerOn(2)
	hov, err := opener{m: m, owner: 2}.OpenTTY(menu.Anchor{Hover: true}, TTYSpec{Width: 10, Height: 4})
	if err != nil || hov == nil {
		t.Fatal(hov, err)
	}
	hov.Pointer(true)
	m.PointerOn(nil)
	time.Sleep(leaveGrace * 3 / 2)
	if !m.HasOpenMenu() {
		t.Fatal("closed under the pointer")
	}
	hov.Pointer(false)
	waitFor(t, "it to close", func() bool { return !m.HasOpenMenu() })
}

func TestThemeReachesALentPanel(t *testing.T) {
	in := make(chan wire.Msg, 8)
	m := New(nil, nil)
	h := &Handle{conn: &Conn{in: in, gone: make(chan struct{})}, wCells: 14, hCells: 6}
	tr := &tree{m: m, foreign: true, panels: []*Handle{h}}
	m.current = tr
	m.theme = wire.MenuTheme{Pad: wire.Pad{Left: 2, Right: 2, Top: 1, Bottom: 1}}

	m.SetTheme(m.theme)
	next := wire.MenuTheme{Pad: wire.Pad{Left: 1, Right: 1}}
	m.SetTheme(next)
	got := <-in
	if got.Type != wire.MsgUpdate || got.Theme.Pad != next.Pad || got.Cols != 12 || got.Rows != 4 {
		t.Errorf("sent %+v", got)
	}
	if len(in) != 0 {
		t.Error("the same theme was news")
	}
}
