// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"errors"
	"fmt"
	"time"

	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

const (
	// how often a plugin drawing a menu is pinged, and how long it may owe
	// the answer
	pingEvery = time.Second
	pongIn    = 3 * time.Second
	maxCells  = 1000
)

// readyIn is how long the first frame may take.
var readyIn = 2 * time.Second

var (
	errHung  = fmt.Errorf("killed, it drew a menu and did not answer ping for %v", pongIn)
	errFlood = errors.New("killed, the terminal it drew a menu in stopped answering")
	errNoTTY = errors.New("menus plugins draw themselves need the bar")
)

// drawing is the part of an openMenu whose menu the plugin draws. Guarded by
// Pool.mu.
type drawing struct {
	width, height int
	handle        menus.TTYHandle
	// proc has the terminal, once lent
	proc           *proc
	lent           bool
	ready          bool
	focus, pointer bool
	// news says one of the above changed
	news chan struct{}
}

type ttyMsg struct {
	Type     string   `json:"type"`
	Open     int      `json:"open"`
	Path     string   `json:"path"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
	PxWidth  int      `json:"px_width"`
	PxHeight int      `json:"px_height"`
	Keyboard bool     `json:"keyboard"`
	Theme    themeMsg `json:"theme"`
}

type themeMsg struct {
	colorsMsg
	Hover    colorsMsg `json:"hover"`
	Pressed  colorsMsg `json:"pressed"`
	Disabled colorsMsg `json:"disabled"`
	// Padding is top, right, bottom, left
	Padding [4]int            `json:"padding"`
	Colors  map[string]string `json:"colors"`
}

type colorsMsg struct {
	Fg string `json:"fg,omitempty"`
	Bg string `json:"bg,omitempty"`
}

type pingMsg struct {
	Type string `json:"type"`
}

func hexColor(rgb uint32) string { return fmt.Sprintf("#%06x", rgb&0xffffff) }

func newTTYMsg(open int, t wire.TTY) ttyMsg {
	colors := func(s wire.MenuStyle) (c colorsMsg) {
		if s.HasFg {
			c.Fg = hexColor(s.Fg)
		}
		if s.HasBg {
			c.Bg = hexColor(s.Bg)
		}
		return c
	}
	th := t.Theme
	m := ttyMsg{
		Type: "menu_tty", Open: open, Path: t.Path, Width: t.Cols, Height: t.Rows,
		PxWidth: t.XPixel, PxHeight: t.YPixel, Keyboard: t.Keyboard,
		Theme: themeMsg{
			colorsMsg: colors(th.MenuStyle), Hover: colors(th.Hover),
			Pressed: colors(th.Pressed), Disabled: colors(th.Disabled),
			Padding: [4]int{th.Pad.Top, th.Pad.Right, th.Pad.Bottom, th.Pad.Left},
			Colors:  make(map[string]string, len(th.Colors)),
		},
	}
	for name, c := range th.Colors {
		m.Theme.Colors[name] = hexColor(c)
	}
	return m
}

// drawLine handles the messages about a menu the plugin draws.
func (m *openMenu) drawLine(msg message) {
	if msg.kind == "menu_draw" {
		switch {
		case msg.width == 0:
			return // warned about already
		case m.draw != nil:
			m.draw.width, m.draw.height = msg.width, msg.height
			m.draw.changed()
		case m.answered:
			m.s.note("menu_draw for a menu that is a list already")
		default:
			m.answered = true
			m.draw = &drawing{width: msg.width, height: msg.height, news: make(chan struct{}, 1)}
			m.showDrawn()
		}
		return
	}
	d := m.draw
	if d == nil || !d.lent {
		m.s.note(msg.kind + " before menu_tty, ignored")
		return
	}
	switch msg.kind {
	case "menu_ready":
		d.ready = true
	case "menu_focus":
		d.focus = msg.in
	case "menu_pointer":
		d.pointer = msg.in
	}
	d.changed()
}

func (d *drawing) changed() {
	select {
	case d.news <- struct{}{}:
	default:
	}
}

// showDrawn gets the plugin a terminal, unless the moment for it has passed.
func (m *openMenu) showDrawn() {
	if m.tooLate() {
		m.ended()
		return
	}
	h, d := m.h, m.draw
	spec := menus.TTYSpec{Width: d.width, Height: d.height, Key: m.key}
	h.spawn(func() {
		var handle menus.TTYHandle
		err := errNoTTY
		if o, ok := h.menus().(menus.TTYOpener); ok {
			handle, err = o.OpenTTY(m.at, spec)
		}
		p := m.s.pool
		p.mu.Lock()
		if err != nil {
			m.s.note(fmt.Sprintf("menu_draw: %v", err))
		}
		if err != nil || handle == nil {
			m.ended()
			p.mu.Unlock()
			return
		}
		d.handle = handle
		if m.closed {
			go handle.Close()
		}
		p.mu.Unlock()
		m.serve(spec)
		p.mu.Lock()
		m.ended()
		p.mu.Unlock()
	})
}

// serve passes things between the plugin and its panel until that is gone.
func (m *openMenu) serve(was menus.TTYSpec) {
	p, d := m.s.pool, m.draw
	var ready, focus, pointer bool
	var late <-chan time.Time
	stalled := d.handle.Stalled()
	for {
		select {
		case <-d.handle.Done():
			return
		case t := <-d.handle.Changes():
			p.mu.Lock()
			if !m.closed && m.s.proc != nil {
				if !d.lent {
					d.lent, d.proc = true, m.s.proc
					late = time.After(readyIn)
					m.s.watch()
				}
				m.s.proc.send(newTTYMsg(m.open, t))
			}
			p.mu.Unlock()
		case <-late:
			p.mu.Lock()
			if !d.ready && !m.closed {
				m.s.note(fmt.Sprintf("no menu_ready within %v of menu_tty, closing the menu", readyIn))
				m.close()
			}
			p.mu.Unlock()
		case <-stalled:
			stalled = nil
			// even if the menu is closed by now, the panel can't be
			if d.proc != nil {
				d.proc.kill(errFlood)
			}
		case <-d.news:
			p.mu.Lock()
			now := *d
			p.mu.Unlock()
			if now.width != was.Width || now.height != was.Height {
				was.Width, was.Height = now.width, now.height
				d.handle.Resize(now.width, now.height)
			}
			if now.ready && !ready {
				ready = true
				d.handle.Reveal()
			}
			if now.focus != focus {
				focus = now.focus
				d.handle.Focus(focus)
			}
			if now.pointer != pointer {
				pointer = now.pointer
				d.handle.Pointer(pointer)
			}
		}
	}
}

// draws is whether the plugin has a terminal to draw in.
func (s *shared) draws() bool {
	for _, m := range s.menus {
		if m.draw != nil && m.draw.lent {
			return true
		}
	}
	return false
}

// watch pings the plugin for as long as it draws in a terminal, and kills it
// when it stops answering.
func (s *shared) watch() {
	if s.watching {
		return
	}
	s.watching, s.owes = true, time.Time{}
	p, pr := s.pool, s.proc
	go func() {
		tick := time.NewTicker(pingEvery)
		defer tick.Stop()
		p.mu.Lock()
		defer p.mu.Unlock()
		for s.proc == pr && s.draws() {
			if !s.owes.IsZero() && time.Since(s.owes) >= pongIn {
				pr.kill(errHung)
				break
			}
			if s.owes.IsZero() {
				s.owes = time.Now()
			}
			pr.send(pingMsg{Type: "ping"})
			p.mu.Unlock()
			<-tick.C
			p.mu.Lock()
		}
		s.watching = false
	}()
}
