// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"os"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"golang.org/x/sys/unix"
)

// ttyKind is a menu whose panel's terminal goes to another program.
const ttyKind = "tty"

const (
	// how often kitty is asked for a sign of life while a program draws in
	// one of its panels, and how long it may take
	beatEvery = time.Second
	beatWait  = time.Second
	// a closed terminal's name goes to the next one opened. holding on to it
	// keeps a program that is late from drawing in somebody's shell
	ttyHold = 5 * time.Second
)

// TTYOpener opens menus another program draws. What [menu.Menus] a bar's
// module gets is one.
type TTYOpener interface {
	// OpenTTY gets a panel and hands out its terminal. Like OpenListH it
	// blocks, and a nil handle without an error means the menu toggled
	// closed.
	OpenTTY(at menu.Anchor, s TTYSpec) (TTYHandle, error)
}

// TTYSpec describes a menu another program draws.
type TTYSpec struct {
	// Size in cells, inside theme.menus padding.
	Width, Height int
	// Key subdivides the opening module for toggle purposes.
	Key string
}

// TTYHandle drives a menu another program draws. The panel is never used
// again after it.
type TTYHandle interface {
	// Changes has the terminal once it can be drawn in, and again whenever
	// something about it changed. Only the newest is kept.
	Changes() <-chan wire.TTY
	// Reveal shows the menu, which waits off-screen until its first frame.
	Reveal()
	// Resize takes a size like TTYSpec's.
	Resize(width, height int)
	// Focus and Pointer pass on what only the program can see: the panel
	// having the keyboard, and the pointer on it.
	Focus(in bool)
	Pointer(in bool)
	// Stalled closes when kitty stops answering. Whatever draws in the
	// panel has to die for the bar to come back.
	Stalled() <-chan struct{}
	Close()
	Done() <-chan struct{}
}

type ttyHandle struct {
	h       *Handle
	changes chan wire.TTY
	stalled chan struct{}

	mu      sync.Mutex
	focused bool
}

func (o opener) OpenTTY(at menu.Anchor, s TTYSpec) (TTYHandle, error) {
	m := o.m
	w, ht := m.ttySize(s.Width, s.Height)
	h, err := m.openRoot(owner{id: o.owner, key: s.Key}, ttyKind, at, w, ht, true)
	if h == nil {
		return nil, err
	}
	t := &ttyHandle{h: h, changes: make(chan wire.TTY, 1), stalled: make(chan struct{})}
	go t.run()
	return t, err
}

func (m *Menus) ttySize(w, h int) (int, int) {
	pad := m.currentTheme().Pad
	w, h = w+pad.X(), h+pad.Y()
	if most := m.screenCells(); most > 0 {
		w = min(w, most)
	}
	return w, h
}

func (t *ttyHandle) run() {
	var once sync.Once
	for m := range t.h.Messages() {
		switch m.Type {
		case wire.MsgTTY:
			select {
			case <-t.changes:
			default:
			}
			t.changes <- *m.TTY
		case wire.MsgStalled:
			once.Do(func() { close(t.stalled) })
		}
	}
}

func (t *ttyHandle) Changes() <-chan wire.TTY { return t.changes }
func (t *ttyHandle) Stalled() <-chan struct{} { return t.stalled }
func (t *ttyHandle) Done() <-chan struct{}    { return t.h.Done() }
func (t *ttyHandle) Close()                   { t.h.Close() }
func (t *ttyHandle) Reveal()                  { _ = t.h.Send(wire.Msg{Type: wire.MsgReveal}) }

func (t *ttyHandle) Resize(width, height int) {
	w, h := t.h.tree.m.ttySize(width, height)
	_ = t.h.Send(wire.Msg{Type: wire.MsgResize, Cols: w, Rows: h})
}

func (t *ttyHandle) Focus(in bool) {
	t.mu.Lock()
	had := t.focused
	t.focused = in
	t.mu.Unlock()
	switch {
	case in:
		t.h.tree.focusGained(t.h)
	case had:
		// compositors can report one lost before it was ever there
		t.h.tree.focusLost(t.h)
	}
}

func (t *ttyHandle) Pointer(in bool) { t.h.tree.setInside(t.h, in) }

// themeTTY tells an open menu another program draws about a new theme.
func (m *Menus) themeTTY(old, now wire.MenuTheme) {
	m.mu.Lock()
	t := m.current
	m.mu.Unlock()
	if t == nil || !t.foreign {
		return
	}
	t.mu.Lock()
	panels := append([]*Handle(nil), t.panels...)
	t.mu.Unlock()
	for _, h := range panels {
		h.geoMu.Lock()
		w, ht := h.wCells-old.Pad.X()+now.Pad.X(), h.hCells-old.Pad.Y()+now.Pad.Y()
		h.geoMu.Unlock()
		// its queue may be full, the bar does not wait for that
		go func() { _ = h.Send(wire.Msg{Type: wire.MsgUpdate, Theme: &now, Cols: w, Rows: ht}) }()
	}
}

// lend hands the panel's terminal to whoever draws this menu and keeps only
// the panel around it. The panel is closed afterwards, there is no telling
// what state its terminal is in or who still has it open.
func (s *Session) lend(ctrl <-chan wire.Msg) {
	// one of our own: sizes are asked of it, and it outlives the panel
	tty, err := os.OpenFile(s.p.TTYName(), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		logging.Log.Warn().Msgf("menus: lending a panel's terminal: %v", err)
		return
	}
	defer time.AfterFunc(ttyHold, func() { _ = tty.Close() })
	cols, rows := s.vx.Window().Size()
	s.vx.Close()
	go s.watchKitty()

	tell := func() {
		t := wire.TTY{Path: tty.Name(), Keyboard: !s.passive, Theme: s.Theme()}
		if ws, err := unix.IoctlGetWinsize(int(tty.Fd()), unix.TIOCGWINSZ); err == nil {
			t.Cols, t.Rows, t.XPixel, t.YPixel = int(ws.Col), int(ws.Row), int(ws.Xpixel), int(ws.Ypixel)
			s.setSize(t.Cols, t.Rows, t.XPixel, t.YPixel)
		}
		_ = s.Send(wire.Msg{Type: wire.MsgTTY, TTY: &t})
	}
	resize := func(c, r int) {
		if c == cols && r == rows && !s.insetStale() {
			return
		}
		s.Resize(c, r)
		cols, rows = c, r
		s.awaitSize(tty, c, r)
	}
	tell()
	for {
		var m wire.Msg
		select {
		case <-s.quitCh:
			return
		case m = <-ctrl:
		}
		switch m.Type {
		case wire.MsgClose:
			s.closeLent()
			return
		case wire.MsgReveal:
			if s.revealed.Swap(true) {
				continue
			}
			// the frame came over the terminal and the move goes over the
			// socket: one round trip lets kitty catch up
			_ = s.p.Event(beatEvent)
			geo := s.Geometry()
			s.reveal(geo.PanelX, geo.PanelY)
			continue
		case wire.MsgFocus:
			s.takeKeyboard()
		case wire.MsgResize:
			resize(m.Cols, m.Rows)
		case wire.MsgUpdate:
			if m.Theme == nil {
				continue
			}
			s.setTheme(*m.Theme)
			applyMenuSurface(s.p, *m.Theme)
			geo := s.Geometry()
			geo.Inset = m.Theme.Pad
			s.setGeometry(geo)
			resize(m.Cols, m.Rows)
		default:
			continue
		}
		tell()
	}
}

// closeLent closes the panel. The pool would do it too, but here somebody
// still listens if a stuck kitty can't.
func (s *Session) closeLent() {
	closed := make(chan struct{})
	go func() {
		_ = s.p.Close()
		close(closed)
	}()
	select {
	case <-closed:
		return
	case <-time.After(beatWait):
	}
	_ = s.Send(wire.Msg{Type: wire.MsgStalled})
	select {
	case <-closed:
	case <-s.quitCh:
	}
}

// awaitSize waits for kitty to give the terminal its new size.
func (s *Session) awaitSize(tty *os.File, cols, rows int) {
	late := time.After(resizeWait)
	for {
		ws, err := unix.IoctlGetWinsize(int(tty.Fd()), unix.TIOCGWINSZ)
		if err != nil || int(ws.Col) == cols && int(ws.Row) == rows {
			return
		}
		select {
		case <-s.quitCh:
			return
		case <-late:
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// beatEvent is one no shader listens for.
const beatEvent = "pawbar_beat"

// watchKitty reports kitty not answering, until the panel is gone: one that
// is stuck does not close its panels either.
func (s *Session) watchKitty() {
	for {
		answered := make(chan struct{})
		go func() {
			// a refusal is an answer too
			_ = s.p.Event(beatEvent)
			close(answered)
		}()
		select {
		case <-answered:
		case <-s.p.Done():
			return
		case <-time.After(beatWait):
			logging.Log.Warn().Msg("menus: kitty stopped answering under a menu another program draws")
			_ = s.Send(wire.Msg{Type: wire.MsgStalled})
			<-answered
		}
		select {
		case <-s.p.Done():
			return
		case <-time.After(beatEvery):
		}
	}
}
