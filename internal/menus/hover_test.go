// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"slices"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
)

func hoverFor(t *testing.T, m *Menus, id int) *Handle {
	t.Helper()
	m.PointerOn(id)
	h, err := m.openRoot(owner{id: id}, "test", menu.Anchor{Hover: true}, 10, 2, true)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (l *panelLink) sent() (passive []bool, focus int, catch []bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.passive), l.focus, slices.Clone(l.catch)
}

func TestHoveredMenuGoesWithThePointer(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	h := hoverFor(t, m, 1)
	if h == nil {
		t.Fatal("nothing opened")
	}
	if hoverFor(t, m, 1) != nil || !m.HasOpenMenu() {
		t.Fatal("coming back to the module has to leave its menu alone")
	}

	// across to the menu, a while in there, and off
	m.PointerOn(nil)
	time.Sleep(leaveGrace / 2)
	h.tree.setInside(h, true)
	time.Sleep(leaveGrace * 3 / 2)
	if !m.HasOpenMenu() {
		t.Fatal("closed under the pointer")
	}
	h.tree.setInside(h, false)
	waitFor(t, "it to close", func() bool { return !m.HasOpenMenu() })

	passive, focus, catch := l.sent()
	if !slices.Equal(passive, []bool{true}) || focus != 0 {
		t.Fatalf("passive %v, focus %d: a hovered menu took the keyboard", passive, focus)
	}
	if slices.Contains(catch, true) {
		t.Fatal("a hovered menu caught outside clicks")
	}
}

func TestClickKeepsAHoveredMenu(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	h := hoverFor(t, m, 1)

	// a click that opens nothing leaves it as it was
	m.BarPressed(true)
	m.BarClicked()
	time.Sleep(2 * claimGrace)
	if _, stays := m.Up(); stays || !m.HasOpenMenu() {
		t.Fatal("an unrelated click changed the menu")
	}

	m.BarPressed(true)
	if openFor(t, m, 1) != nil {
		t.Fatal("the click opened a second menu")
	}
	m.BarClicked()
	m.PointerOn(nil)
	time.Sleep(leaveGrace + 2*claimGrace)
	if _, stays := m.Up(); !stays {
		t.Fatal("the click did not keep it open")
	}
	waitFor(t, "the keyboard", func() bool { _, focus, _ := l.sent(); return focus == 1 })
	if _, _, catch := l.sent(); !slices.Equal(catch, []bool{false, true}) {
		t.Fatalf("catch went %v", catch)
	}
	if hoverFor(t, m, 2) != nil {
		t.Fatal("a hover took over a clicked menu")
	}
	if openFor(t, m, 1); m.HasOpenMenu() {
		t.Fatal("the second click has to close it")
	}
	<-h.Done()
}

func TestSwitchOnHover(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	m.SetSwitchOnHover(true)
	openFor(t, m, 1)
	if hoverFor(t, m, 2) == nil {
		t.Fatal("the menu did not move over")
	}
	m.PointerOn(nil)
	time.Sleep(leaveGrace * 3 / 2)
	if owner, stays := m.Up(); owner != 2 || !stays {
		t.Fatalf("owner %v, stays %v", owner, stays)
	}
	if passive, _, _ := l.sent(); !slices.Equal(passive, []bool{false, false}) {
		t.Fatalf("passive %v, want the keyboard to move along", passive)
	}
}

func TestLateHoverOpensNothing(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	m.PointerOn(2)
	h, err := m.openRoot(owner{id: 1}, "test", menu.Anchor{Hover: true}, 10, 2, true)
	if h != nil || err != nil {
		t.Fatalf("got %v, %v", h, err)
	}
}

func TestReturningWhileItClosesOpensAgain(t *testing.T) {
	l := &panelLink{stuck: true}
	m := New(l, nil)
	h := hoverFor(t, m, 1)
	h.tree.close()
	if owner, _ := m.Up(); owner != nil {
		t.Fatal("a closing menu still counts as open")
	}
	if hoverFor(t, m, 1) == nil {
		t.Fatal("the closing menu swallowed the hover")
	}
}

func TestAlignPerWayOfOpening(t *testing.T) {
	m := New(&panelLink{}, nil)
	click, _ := menu.ParseAlign("bar start")
	hover, _ := menu.ParseAlign("module end")
	own, _ := menu.ParseAlign("pointer center")
	m.SetAlign(click, hover)
	m.SetSwitchOnHover(true)
	open := func(id int, at menu.Anchor, want menu.Align) {
		t.Helper()
		m.PointerOn(id)
		h, err := m.openRoot(owner{id: id}, "test", at, 10, 2, true)
		if err != nil || h == nil {
			t.Fatalf("open: %v %v", h, err)
		}
		if got := h.Geometry().Align; got != want.Edge {
			t.Errorf("menu %d: edge %v, want %v", id, got, want.Edge)
		}
	}
	open(1, menu.Anchor{Hover: true}, hover)
	open(2, menu.Anchor{Hover: true, Align: own}, own)
	open(3, menu.Anchor{}, click)
	// moves a clicked menu
	open(4, menu.Anchor{Hover: true}, click)
	m.Close()
}
