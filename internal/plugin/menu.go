// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
)

const (
	// answerIn is how late a menu may still come up after its click
	answerIn = 5 * time.Second
	// loadIn is how long a submenu waits for its rows. the whole menu waits
	// with it
	loadIn       = 2 * time.Second
	maxMenuDepth = 8
	// how many unanswered opens are remembered
	maxUnanswered = 32
)

// row is one line of a menu as the plugin sent it.
type row struct {
	menu.Item
	id   string
	sub  []row
	load bool
}

// rows reads a list of rows, what being where it was found.
func (p *parser) rows(v any, what string, depth int) []row {
	list, ok := v.([]any)
	if !ok {
		p.warn("%s must be a list", what)
		return nil
	}
	if depth >= maxMenuDepth {
		p.warn("submenus go %d deep at most", maxMenuDepth)
		return nil
	}
	var out []row
	for _, e := range list {
		f, ok := e.(fields)
		if !ok {
			p.warn("%s must hold objects", what)
			continue
		}
		out = append(out, p.row(f, depth))
	}
	return out
}

func (p *parser) row(f fields, depth int) row {
	r := row{id: p.id(f)}
	if r.Separator = p.flag(f, "separator"); r.Separator {
		return r
	}
	r.Label = p.text(f, "label")
	r.Glyph = p.text(f, "glyph")
	r.Disabled = p.flag(f, "disabled")
	r.Checked = p.flag(f, "checked")
	r.KeepOpen = p.flag(f, "keep_open")
	switch t := p.text(f, "toggle"); t {
	case "":
	case "check":
		r.Toggle = menu.ToggleCheck
	case "radio":
		r.Toggle = menu.ToggleRadio
	default:
		p.warn("toggle %q: it is check or radio", t)
	}
	if ic := p.icon(f); ic != nil {
		r.IconName, r.IconData = ic.Name, ic.PNG
		if ic.Path != "" {
			r.IconName = ic.Path
		}
	}
	switch sub := f["submenu"].(type) {
	case nil:
	case bool:
		r.load = sub
	case []any:
		r.sub = p.rows(sub, "submenu", depth+1)
	default:
		p.warn("submenu must be a list of rows, or true to load them later")
	}
	if r.id == "" && !r.Disabled && (r.sub == nil || r.load) {
		p.warn("menu row %q has no id, choosing it can't say which it was", r.Label)
	}
	return r
}

// openMenu is one number a menu verb went out with. Guarded by Pool.mu.
type openMenu struct {
	s    *shared
	h    *Holder
	open int
	at   menu.Anchor
	key  string
	sent time.Time

	// answered once the plugin has sent rows
	answered bool
	closed   bool
	handle   menu.ListHandle
	rows     []row
	// loaded are the rows of submenus that came later, by id
	loaded map[string][]row
	waits  map[string]chan struct{}
	// updating is a goroutine passing on rows, stale that it has to go again
	updating, stale bool

	// draw is set for a menu the plugin draws itself, which has no rows
	draw *drawing
}

// menuKey tells a module's menus apart, the same one again closes it.
func menuKey(v module.VerbDef, a module.VerbArgs) string {
	return strings.Join(append([]string{v.Name, a.Region}, a.Args...), "\x00")
}

func (s *shared) expectMenu(h *Holder, v module.VerbDef, a module.VerbArgs) int {
	s.pool.open++
	n := s.pool.open
	for k, m := range s.menus {
		if !m.answered && k <= n-maxUnanswered {
			delete(s.menus, k)
		}
	}
	s.menus[n] = &openMenu{
		s: s, h: h, open: n, at: a.Anchor(), key: menuKey(v, a), sent: time.Now(),
		loaded: map[string][]row{}, waits: map[string]chan struct{}{},
	}
	return n
}

func (s *shared) menuLine(msg message) {
	if msg.open == 0 {
		return
	}
	m := s.menus[msg.open]
	if m == nil {
		// one that just closed is nobody's mistake
		if msg.open > s.pool.open {
			s.note(fmt.Sprintf("%s: no verb came with open %d", msg.kind, msg.open))
		}
		return
	}
	switch msg.kind {
	case "menu":
		if len(msg.rows) == 0 {
			s.note("menu without rows, ignored")
			return
		}
		if m.draw != nil {
			s.note("menu for one opened with menu_draw, ignored")
			return
		}
		m.rows = msg.rows
		if m.answered {
			m.update()
			return
		}
		m.answered = true
		m.show()
	case "submenu":
		if msg.id == "" {
			s.note("submenu without the id of its row")
			return
		}
		m.loaded[msg.id] = msg.rows
		if w := m.waits[msg.id]; w != nil {
			delete(m.waits, msg.id)
			close(w)
			return
		}
		m.update()
	case "menu_draw", "menu_ready", "menu_focus", "menu_pointer":
		m.drawLine(msg)
	case "menu_close":
		m.close()
		if !m.answered {
			delete(s.menus, m.open)
		}
	}
}

// tooLate is whether nobody waits for the menu anymore.
func (m *openMenu) tooLate() bool {
	for _, o := range m.s.menus {
		if o.h == m.h && o.open > m.open {
			return true
		}
	}
	return time.Since(m.sent) > answerIn || m.h.gone || m.h.menus == nil
}

// show opens the menu, unless the moment for it has passed.
func (m *openMenu) show() {
	if m.tooLate() {
		m.ended()
		return
	}
	h := m.h
	items := m.items(m.rows)
	h.spawn(func() {
		handle, err := h.menus().OpenListH(m.at, &menu.List{Items: items, Key: m.key})
		p := m.s.pool
		p.mu.Lock()
		if err != nil {
			m.s.note(fmt.Sprintf("menu: %v", err))
		}
		if err != nil || handle == nil {
			m.ended()
			p.mu.Unlock()
			return
		}
		m.handle = handle
		if m.closed {
			go handle.Close()
		} else if m.stale {
			m.update()
		}
		p.mu.Unlock()

		<-handle.Done()
		p.mu.Lock()
		m.ended()
		p.mu.Unlock()
	})
}

// update shows the rows as they are now. It is slow, and an open submenu may
// ask the plugin again, so never on the goroutine that reads the plugin.
func (m *openMenu) update() {
	m.stale = true
	if m.handle == nil || m.updating || m.closed {
		return
	}
	m.updating = true
	go func() {
		p := m.s.pool
		p.mu.Lock()
		defer p.mu.Unlock()
		for m.stale && !m.closed {
			m.stale = false
			items := m.items(m.rows)
			p.mu.Unlock()
			m.handle.Update(items)
			p.mu.Lock()
		}
		m.updating = false
	}()
}

// close takes the menu off the screen, or keeps it from getting there.
func (m *openMenu) close() {
	if m.closed {
		return
	}
	m.closed = true
	for id, w := range m.waits {
		delete(m.waits, id)
		close(w)
	}
	if m.handle != nil {
		go m.handle.Close()
	}
	if m.draw != nil && m.draw.handle != nil {
		go m.draw.handle.Close()
	}
}

// ended tells the plugin the menu is gone.
func (m *openMenu) ended() {
	m.close()
	if m.s.menus[m.open] != m {
		return
	}
	delete(m.s.menus, m.open)
	m.send("menu_closed", "")
}

func (m *openMenu) send(kind, id string) {
	if m.s.proc != nil {
		m.s.proc.send(menuMsg{Type: kind, Open: m.open, ID: id})
	}
}

// dropMenus closes the menus of h, or all of them for nil. The plugin is not
// told, it is gone or on its way.
func (s *shared) dropMenus(h *Holder) {
	for n, m := range s.menus {
		if h == nil || m.h == h {
			m.close()
			delete(s.menus, n)
			if h != nil && m.answered {
				m.send("menu_closed", "")
			}
		}
	}
}

func (m *openMenu) items(rows []row) []menu.Item {
	out := make([]menu.Item, len(rows))
	for i, r := range rows {
		it := r.Item
		if r.sub != nil {
			it.Submenu = m.items(r.sub)
		}
		if r.load {
			it.HasSubmenu = true
			it.LoadSubmenu = func() []menu.Item { return m.load(r.id) }
		}
		switch {
		case it.HasSubmenu || it.Submenu != nil:
			it.KeepOpen = true // a click on the arrow is not a choice
		case r.id != "":
			it.OnClick = func() {
				m.s.pool.mu.Lock()
				defer m.s.pool.mu.Unlock()
				if m.s.menus[m.open] == m {
					m.send("menu_click", r.id)
				}
			}
		}
		out[i] = it
	}
	return out
}

// load asks for the rows of a submenu and waits for them. An update of a menu
// passes here too, that takes what is already known.
func (m *openMenu) load(id string) []menu.Item {
	p := m.s.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	if rows, ok := m.loaded[id]; ok && m.updating {
		return m.items(rows)
	}
	if m.closed || m.s.proc == nil {
		return nil
	}
	w := m.waits[id]
	if w == nil {
		w = make(chan struct{})
		m.waits[id] = w
		m.send("menu_load", id)
	}
	p.mu.Unlock()
	select {
	case <-w:
	case <-time.After(loadIn):
	}
	p.mu.Lock()
	if m.waits[id] == w {
		delete(m.waits, id)
		m.s.note(fmt.Sprintf("no submenu for menu_load %q within %v", id, loadIn))
	}
	return m.items(slices.Clone(m.loaded[id]))
}
