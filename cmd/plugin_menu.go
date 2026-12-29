// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"fmt"
	"strconv"
	"sync"

	"github.com/nekorg/pawbar/internal/menus/menu"
)

// termMenus shows the menus of `plugin run` as text, to pick from by number.
type termMenus struct {
	out *pluginPrinter

	mu  sync.Mutex
	cur *termMenu
}

type termMenu struct {
	key  string
	rows []menu.Item
	// open are the submenus gone into, shown last
	open []openSub
	done chan struct{}
	all  *termMenus
}

type openSub struct {
	row  int
	rows []menu.Item
}

func (t *termMenus) Open(menu.Anchor, menu.Spec) error { return fmt.Errorf("no such menus here") }

func (t *termMenus) OpenList(at menu.Anchor, l *menu.List) error {
	_, err := t.OpenListH(at, l)
	return err
}

func (t *termMenus) OpenListH(_ menu.Anchor, l *menu.List) (menu.ListHandle, error) {
	t.mu.Lock()
	old := t.cur
	t.mu.Unlock()
	if old != nil {
		old.Close()
		if old.key == l.Key {
			return nil, nil
		}
	}
	m := &termMenu{key: l.Key, rows: l.Items, done: make(chan struct{}), all: t}
	t.mu.Lock()
	t.cur = m
	t.mu.Unlock()
	m.print(l.Items)
	return m, nil
}

func (m *termMenu) Done() <-chan struct{} { return m.done }

func (m *termMenu) Close() {
	m.all.mu.Lock()
	defer m.all.mu.Unlock()
	if m.all.cur == m {
		m.all.cur = nil
		close(m.done)
		m.all.out.line('=', "menu closed")
	}
}

func (m *termMenu) Update(rows []menu.Item) {
	m.all.mu.Lock()
	m.rows = rows
	was := m.open
	m.all.mu.Unlock()
	var open []openSub
	for _, o := range was {
		if o.row >= len(rows) {
			break
		}
		sub := under(rows[o.row])
		if len(sub) == 0 {
			break
		}
		open, rows = append(open, openSub{o.row, sub}), sub
	}
	m.all.mu.Lock()
	m.open = open
	m.all.mu.Unlock()
	m.print(rows)
}

func under(it menu.Item) []menu.Item {
	if it.Submenu == nil && it.LoadSubmenu != nil {
		return it.LoadSubmenu()
	}
	return it.Submenu
}

func (m *termMenu) print(rows []menu.Item) {
	m.all.out.line('=', "menu, :pick a number or :close")
	for i, r := range rows {
		if r.Separator {
			m.all.out.line('=', "      ----")
			continue
		}
		mark := "   "
		switch {
		case r.Toggle != menu.ToggleNone && r.Checked:
			mark = "[x]"
		case r.Toggle != menu.ToggleNone:
			mark = "[ ]"
		case r.Glyph != "":
			mark = " " + r.Glyph + " "
		}
		s := fmt.Sprintf("  %2d %s %s", i+1, mark, r.Label)
		if r.HasSubmenu || r.Submenu != nil {
			s += " >"
		}
		if r.Disabled {
			s += "  (disabled)"
		}
		m.all.out.line('=', s)
	}
}

// pick chooses a row of the open menu, blocking while a submenu loads.
func (t *termMenus) pick(word string) {
	t.mu.Lock()
	m := t.cur
	if m == nil {
		t.mu.Unlock()
		t.out.line('#', "no menu is open")
		return
	}
	rows := m.rows
	if n := len(m.open); n > 0 {
		rows = m.open[n-1].rows
	}
	t.mu.Unlock()
	n, err := strconv.Atoi(word)
	if err != nil || n < 1 || n > len(rows) || rows[n-1].Separator || rows[n-1].Disabled {
		t.out.line('#', "no row "+word+" to pick")
		return
	}
	it := rows[n-1]
	if it.HasSubmenu || it.Submenu != nil {
		sub := under(it)
		if len(sub) == 0 {
			t.out.line('#', "the submenu is empty")
			return
		}
		t.mu.Lock()
		m.open = append(m.open, openSub{n - 1, sub})
		t.mu.Unlock()
		m.print(sub)
		return
	}
	if it.OnClick != nil {
		it.OnClick()
	}
	if !it.KeepOpen {
		m.Close()
	}
}

func (t *termMenus) close() {
	t.mu.Lock()
	m := t.cur
	t.mu.Unlock()
	if m == nil {
		t.out.line('#', "no menu is open")
		return
	}
	m.Close()
}
