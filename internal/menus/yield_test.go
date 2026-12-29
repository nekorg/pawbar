// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

// panelLink lends fake panels that answer MsgClose the way a host does.
type panelLink struct {
	mu       sync.Mutex
	acquired int
	released []bool
	kept     int
	opened   []string
	menu     []bool
	stuck    bool
	passive  []bool
	focus    int
	catch    []bool
}

func (l *panelLink) Acquire() (*Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.acquired++
	in, out, gone := make(chan wire.Msg, 8), make(chan wire.Msg, 8), make(chan struct{})
	go func() {
		for {
			var m wire.Msg
			select {
			case m = <-in:
			case <-gone:
				return
			}
			l.mu.Lock()
			stuck := l.stuck
			switch m.Type {
			case wire.MsgOpen:
				l.opened = append(l.opened, m.Kind)
				l.passive = append(l.passive, m.Passive)
			case wire.MsgFocus:
				l.focus++
			case wire.MsgClose:
				if m.Keep {
					l.kept++
				}
				if !stuck {
					out <- wire.Msg{Type: wire.MsgClosed}
				}
			}
			l.mu.Unlock()
		}
	}()
	return &Conn{in: in, out: out, gone: gone, release: func(warm bool) {
		l.mu.Lock()
		l.released = append(l.released, warm)
		l.mu.Unlock()
		close(gone)
	}}, nil
}
func (l *panelLink) Pointer(bool) {}
func (l *panelLink) Dismiss()     {}
func (l *panelLink) Menu(on, catch bool) {
	l.mu.Lock()
	l.menu = append(l.menu, on)
	l.catch = append(l.catch, catch)
	l.mu.Unlock()
}

func (l *panelLink) state() (acquired, kept int, released, menu []bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.acquired, l.kept, slices.Clone(l.released), slices.Clone(l.menu)
}

func openFor(t *testing.T, m *Menus, id int) *Handle {
	t.Helper()
	h, err := m.openRoot(owner{id: id}, "test", menu.Anchor{}, 10, 2, true)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestNextMenuTakesTheOpenPanel(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	first := openFor(t, m, 1)
	second := openFor(t, m, 2)

	select {
	case <-first.Done():
	case <-time.After(time.Second):
		t.Fatal("the first menu never ended")
	}
	if first.conn != second.conn {
		t.Fatal("the second menu got another panel")
	}
	// the first menu's reader reports its end late, the state must hold
	time.Sleep(20 * time.Millisecond)
	acquired, kept, released, on := l.state()
	if acquired != 1 || kept != 1 || len(released) != 0 {
		t.Fatalf("acquired %d, kept %d, released %v", acquired, kept, released)
	}
	if !slices.Equal(on, []bool{true}) {
		t.Fatalf("menu state went %v, want it to stay on", on)
	}

	second.Close()
	<-second.Done()
	waitFor(t, "the panel to go back", func() bool {
		_, _, released, _ := l.state()
		return slices.Equal(released, []bool{true})
	})
}

func TestStuckMenuDoesNotHoldUpTheNext(t *testing.T) {
	l := &panelLink{stuck: true}
	m := New(l, nil)
	first := openFor(t, m, 1)
	second := openFor(t, m, 2)
	if second == nil || first.conn == second.conn {
		t.Fatal("the second menu needs a panel of its own")
	}
	if acquired, _, released, _ := l.state(); acquired != 2 || !slices.Equal(released, []bool{false}) {
		t.Fatalf("acquired %d, released %v", acquired, released)
	}
}

func TestSameModuleStillToggles(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)
	openFor(t, m, 1)
	m.BarPressed(true)
	if h := openFor(t, m, 1); h != nil {
		t.Fatal("the second click opened another menu")
	}
	m.BarClicked()
	if m.HasOpenMenu() {
		t.Fatal("still open")
	}
	if _, kept, _, _ := l.state(); kept != 0 {
		t.Fatal("a toggled menu has nothing to hand over to")
	}
}

func TestBarClicksAndTheOpenMenu(t *testing.T) {
	l := &panelLink{}
	m := New(l, nil)

	openFor(t, m, 1)
	m.BarPressed(false)
	waitFor(t, "a click on nothing to close it", func() bool { return !m.HasOpenMenu() })

	openFor(t, m, 2)
	m.BarPressed(true)
	time.Sleep(2 * claimGrace)
	if !m.HasOpenMenu() {
		t.Fatal("closed while the button was still down")
	}
	m.BarClicked()
	waitFor(t, "a click that opens nothing to close it", func() bool { return !m.HasOpenMenu() })

	openFor(t, m, 3)
	m.BarPressed(true)
	openFor(t, m, 4)
	m.BarClicked()
	time.Sleep(2 * claimGrace)
	if !m.HasOpenMenu() {
		t.Fatal("the click closed the menu it opened")
	}
}
