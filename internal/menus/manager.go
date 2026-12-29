// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
)

const (
	// toggleDebounce swallows a re-open that lands just after the same
	// menu closed (e.g. focus loss raced the toggling click).
	toggleDebounce = 300 * time.Millisecond
	// focusGrace is how long a menu tree may be entirely unfocused
	// before it closes; covers the handoff between parent and submenu.
	focusGrace = 250 * time.Millisecond
	// spawnFocusGrace suspends focus-loss closing while a just-acquired
	// panel reveals itself: the parent loses focus as soon as the panel
	// is assigned, but the panel only reports FocusGained once it has
	// rendered off-screen and moved on-screen with exclusive focus.
	// Warm spares are pre-mapped, so this only covers the ~200ms reveal.
	spawnFocusGrace = 1 * time.Second
	// closeWait bounds how long the pool waits for a panel's host to stop
	// after MsgClose before closing the panel under it.
	closeWait = 500 * time.Millisecond
	killWait  = 200 * time.Millisecond
	// parkWait bounds how long the bar waits for a closing panel to park
	// itself and hand the wire back. It has to clear the park's own worst
	// case (a resize round-trip, mapWait) with room to spare: releasing
	// early tells the owner the panel is wedged, and a healthy one is then
	// killed and respawned for nothing.
	parkWait = 3 * time.Second
	// yieldWait bounds the wait for an open menu to hand its panel to the
	// next one. past it the next one gets a spare like any other
	yieldWait = 500 * time.Millisecond
	// claimGrace is how long a clicked module has to open a menu before the
	// one that is open closes. modules open theirs from their own goroutine
	claimGrace = 150 * time.Millisecond
)

// owner identifies who opened a menu, for toggle and one-at-a-time
// semantics. id is the opening module's Ctx pointer (stable per
// instance); key subdivides it (e.g. tray items by bus name).
type owner struct {
	id  any
	key string
}

// openRoot serializes menu switching. It returns the new root handle,
// or nil when the request toggled the open menu closed, only kept a hovered
// one open, came from a hover that no longer counts, was debounced against
// a just-closed menu, or menus are disabled.
func (m *Menus) openRoot(o owner, name string, at menu.Anchor, wCells, hCells int, autoClose bool) (*Handle, error) {
	m.CloseTooltip()
	if m.disabled.Load() {
		logging.Log.Debug().Msgf("menus: not opening %q, menus are disabled", name)
		return nil, nil
	}
	m.mu.Lock()
	cur := m.current
	same := cur != nil && cur.owner == o
	stays := !at.Hover
	if at.Hover && m.over != o.id {
		// the pointer moved on before the module got here
		m.mu.Unlock()
		return nil, nil
	}
	if cur != nil {
		curStays := cur.staysOpen()
		if cur.gone() && (at.Hover || !curStays) {
			// on its way out by itself, not something to toggle or keep
			same = false
		} else if at.Hover {
			if same || curStays && !m.switching {
				m.mu.Unlock()
				return nil, nil
			}
			stays = curStays
		} else if same && !curStays {
			m.mu.Unlock()
			cur.keepOpen()
			return nil, nil
		}
		m.current = nil
	}
	if at.Align == (menu.Align{}) {
		// a hover that moves a clicked menu goes where clicks go
		at.Align = m.alignClick
		if !stays {
			at.Align = m.alignHover
		}
	}
	debounced := !at.Hover && cur == nil && m.lastClosed == o && time.Since(m.lastClosedAt) < toggleDebounce
	m.mu.Unlock()

	// Tearing the old menu down and getting a panel for the new one are both
	// slow — a panel that ignores MsgClose, a pool that has to spawn — and
	// neither is worth stalling every other menu on.
	if same || debounced {
		if cur != nil {
			cur.close()
		}
		return nil, nil
	}

	var p *Conn
	if cur != nil {
		if cur.foreign || name == ttyKind {
			// a terminal somebody else drew in is not one to reuse, and an
			// empty panel is nothing to look at while they start
			cur.close()
		} else {
			p = cur.yield()
		}
	}
	if p == nil {
		var err error
		if p, err = m.acquire(name); err != nil {
			m.syncMenu()
			return nil, err
		}
	}
	_, _, geo := m.clampRoot(at, wCells, hCells)
	t := &tree{m: m, owner: o, foreign: name == ttyKind, autoClose: autoClose, stays: stays, focused: make(map[*Handle]bool), inside: make(map[*Handle]bool)}
	h, err := t.spawn(p, name, wCells, hCells, 0, geo)
	if err != nil {
		p.Release(false)
		m.syncMenu()
		return nil, err
	}

	m.mu.Lock()
	raced := m.current
	m.current = t
	t.setOver(m.over == o.id)
	m.mu.Unlock()
	if raced != nil {
		// Two modules opened a menu at once. Whoever got here last is the one
		// the user is looking at; the other goes away.
		raced.close()
	}
	m.syncMenu()
	return h, nil
}

// syncMenu tells the desk whether this bar has a menu up, and whether outside
// clicks should close it, which is what puts the catchers on screen.
func (m *Menus) syncMenu() {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	m.mu.Lock()
	t := m.current
	m.mu.Unlock()
	on := t != nil && t.dismissable()
	catch := on && t.staysOpen()
	if on != m.menuOn || catch != m.catchOn {
		m.menuOn, m.catchOn = on, catch
		m.link.Menu(on, catch)
	}
}

// acquire gets a panel to put a menu in. It runs with no menu lock held: on
// a pool miss it costs opening a panel.
func (m *Menus) acquire(kind string) (*Conn, error) {
	start := time.Now()
	p, err := m.link.Acquire()
	if err != nil {
		return nil, err
	}
	logging.Log.Debug().Msgf("menus: got a panel for %q in %s", kind, time.Since(start))
	return p, nil
}

// noteClosed records a fully-closed tree; called from the root panel's
// reader goroutine, never with m.mu held by the same goroutine.
func (m *Menus) noteClosed(t *tree) {
	m.mu.Lock()
	if m.current == t {
		m.current = nil
	}
	if t.staysOpen() {
		m.lastClosed = t.owner
		m.lastClosedAt = time.Now()
	}
	m.mu.Unlock()
	if !t.yielded() {
		m.syncMenu()
	}
}

// tree is one open menu: a root panel plus its chain of submenu panels,
// treated as a single unit by focus tracking and one-at-a-time closing.
type tree struct {
	m         *Menus
	owner     owner
	autoClose bool
	// foreign says another program has the terminal
	foreign bool

	mu            sync.Mutex
	panels        []*Handle // [0] = root, deeper submenus after
	closed        bool
	yielding      bool
	focused       map[*Handle]bool
	focusTimer    *time.Timer
	suppressUntil time.Time

	// stays is false for a hovered menu nobody clicked: it closes when the
	// pointer is neither on its module (over) nor on a panel (inside)
	stays      bool
	over       bool
	inside     map[*Handle]bool
	leaveTimer *time.Timer
}

// spawn assigns an acquired panel a menu (kind, size, placement) via MsgOpen
// and appends it to the tree. The caller then streams content (MsgUpdate),
// which the host renders off-screen before revealing itself on-screen.
func (t *tree) spawn(p *Conn, kind string, wCells, hCells, subRow int, geo wire.Geometry) (*Handle, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, errors.New("menu already closed")
	}
	// The panel grabs focus from its parent long before it can report
	// FocusGained; don't let that window read as "the menu lost focus".
	t.suppressUntil = time.Now().Add(spawnFocusGrace)
	if t.focusTimer != nil {
		t.focusTimer.Stop()
		t.focusTimer = nil
	}
	h := &Handle{
		conn:   p,
		tree:   t,
		msgs:   make(chan wire.Msg, 32),
		done:   make(chan struct{}),
		geo:    geo,
		wCells: wCells,
		hCells: hCells,
		subRow: subRow,
	}
	theme := t.m.currentTheme()
	if err := h.Send(wire.Msg{Type: wire.MsgOpen, Kind: kind, Passive: !t.stays, Geo: &geo, Theme: &theme, Cols: wCells, Rows: hCells}); err != nil {
		logging.Log.Warn().Msgf("menus: sending open: %v", err)
	}
	t.panels = append(t.panels, h)
	go h.read()
	return h, nil
}

// close tears the whole tree down, deepest panel first. Idempotent and
// bounded: a wedged panel is killed after parkWait.
func (t *tree) close() {
	panels, ok := t.end(false)
	if !ok {
		return
	}
	for i := len(panels) - 1; i >= 0; i-- {
		panels[i].shutdown()
	}
	t.m.syncMenu()
}

// yield closes the tree but leaves its root panel on screen, and returns it
// for the next menu to move into. nil when the panel would not let go in
// time or the tree was closing already. The caller syncs the menu state once
// that menu is up, or the catchers would blink in between.
func (t *tree) yield() *Conn {
	panels, ok := t.end(true)
	if !ok || len(panels) == 0 {
		return nil
	}
	for i := len(panels) - 1; i > 0; i-- {
		panels[i].shutdown()
	}
	return panels[0].yield()
}

// end marks the tree closed and returns its panels, once.
func (t *tree) end(yielding bool) ([]*Handle, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, false
	}
	t.closed = true
	t.yielding = yielding
	if t.focusTimer != nil {
		t.focusTimer.Stop()
	}
	if t.leaveTimer != nil {
		t.leaveTimer.Stop()
	}
	return append([]*Handle(nil), t.panels...), true
}

func (t *tree) yielded() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.yielding
}

// dismissable reports whether an outside click should close the tree.
func (t *tree) dismissable() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.autoClose && !t.closed
}

// closeBelow closes every panel deeper than h (used when the hovered
// submenu changes). Focus-loss detection is suppressed briefly so the
// focus bouncing back to h doesn't count as the tree losing focus.
func (t *tree) closeBelow(h *Handle) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	idx := -1
	for i, p := range t.panels {
		if p == h {
			idx = i
			break
		}
	}
	if idx < 0 || idx == len(t.panels)-1 {
		t.mu.Unlock()
		return
	}
	deeper := append([]*Handle(nil), t.panels[idx+1:]...)
	t.panels = t.panels[:idx+1]
	t.forgetPointer(deeper...)
	t.suppressUntil = time.Now().Add(2 * focusGrace)
	t.mu.Unlock()

	for i := len(deeper) - 1; i >= 0; i-- {
		deeper[i].shutdown()
	}
}

// replaceBelow re-places every panel deeper than h, after h moved or changed
// size. A submenu is positioned against its parent's edge and rows, so a
// parent that resized leaves its whole chain hanging off an edge that is no
// longer there.
func (t *tree) replaceBelow(h *Handle) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	idx := -1
	for i, p := range t.panels {
		if p == h {
			idx = i
			break
		}
	}
	if idx < 0 || idx == len(t.panels)-1 {
		t.mu.Unlock()
		return
	}
	chain := append([]*Handle(nil), t.panels[idx:]...)
	t.mu.Unlock()

	for i := 1; i < len(chain); i++ {
		parent, child := chain[i-1], chain[i]

		parent.geoMu.Lock()
		pGeo, pW := parent.geo, parent.wCells
		parent.geoMu.Unlock()

		child.geoMu.Lock()
		_, _, geo := placeSubmenu(pGeo, pW, child.subRow, child.wCells, child.hCells)
		if geo == child.geo {
			// Nothing moved here, so nothing below it moved either.
			child.geoMu.Unlock()
			return
		}
		child.geo = geo
		child.geoMu.Unlock()

		_ = child.Send(wire.Msg{Type: wire.MsgPlace, Geo: &geo})
	}
}

// panelExited reacts to a panel letting go on its own (Esc, a dead host):
// the root going down takes the tree with it; a submenu going down
// takes only the panels deeper than it.
func (t *tree) panelExited(h *Handle) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	delete(t.focused, h)
	if len(t.panels) > 0 && t.panels[0] == h {
		t.mu.Unlock()
		t.close()
		return
	}
	idx := -1
	for i, p := range t.panels {
		if p == h {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.mu.Unlock()
		return
	}
	deeper := append([]*Handle(nil), t.panels[idx+1:]...)
	t.panels = t.panels[:idx]
	t.forgetPointer(append(deeper, h)...)
	t.suppressUntil = time.Now().Add(2 * focusGrace)
	t.mu.Unlock()

	for i := len(deeper) - 1; i >= 0; i-- {
		deeper[i].shutdown()
	}
}

func (t *tree) focusGained(h *Handle) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.focused[h] = true
	if t.focusTimer != nil {
		t.focusTimer.Stop()
		t.focusTimer = nil
	}
}

func (t *tree) focusLost(h *Handle) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || !t.autoClose {
		return
	}
	t.focused[h] = false
	if time.Now().Before(t.suppressUntil) {
		return
	}
	if t.focusTimer != nil {
		t.focusTimer.Stop()
	}
	t.focusTimer = time.AfterFunc(focusGrace, t.focusTimeout)
}

func (t *tree) focusTimeout() {
	t.mu.Lock()
	if t.closed || time.Now().Before(t.suppressUntil) {
		t.mu.Unlock()
		return
	}
	for _, f := range t.focused {
		if f {
			t.mu.Unlock()
			return
		}
	}
	t.mu.Unlock()
	logging.Log.Debug().Msg("menus: focus left the menu, closing")
	t.close()
}

// Handle is a bar's grip on one live menu panel. The wire comes from the
// pool, already past MsgReady, and this is its only reader.
type Handle struct {
	conn  *Conn
	tree  *tree
	encMu sync.Mutex
	gone  bool // wire dropped; guarded by encMu
	// closing is the escalation armed by shutdown, stopped once the panel
	// has actually let go. Guarded by timerMu.
	timerMu sync.Mutex
	closing *time.Timer
	// heir gets the wire instead of the pool, see yield. Guarded by timerMu.
	heir chan *Conn
	// warm records that the panel parked itself rather than died. Written
	// by read, read by exited, which is read's own defer.
	warm  bool
	msgs  chan wire.Msg
	done  chan struct{}
	geoMu sync.Mutex
	geo   wire.Geometry
	// wCells/hCells are the panel's current size and subRow the parent row
	// it hangs off (meaningless on the root). Together they are what
	// re-placing the chain below a resized panel needs.
	wCells int
	hCells int
	subRow int
}

// Send delivers a message to the panel.
func (h *Handle) Send(m wire.Msg) error {
	h.encMu.Lock()
	defer h.encMu.Unlock()
	if h.gone {
		return errors.New("menus: the panel is gone")
	}
	return h.conn.Send(m)
}

// Messages streams the panel's non-lifecycle messages (clicks, hovers,
// submenu requests). The channel closes when the panel exits; slow
// consumers lose messages rather than blocking the reader.
func (h *Handle) Messages() <-chan wire.Msg { return h.msgs }

// Done closes when this panel has let go of its menu.
func (h *Handle) Done() <-chan struct{} { return h.done }

// Close closes the whole menu this panel belongs to.
func (h *Handle) Close() { h.tree.close() }

// CloseBelow closes any submenus opened from this panel.
func (h *Handle) CloseBelow() { h.tree.closeBelow(h) }

// OpenSub opens a submenu panel next to h, aligned with the item at
// row, replacing any deeper submenu chain.
func (h *Handle) OpenSub(name string, row, wCells, hCells int) (*Handle, error) {
	h.tree.closeBelow(h)
	h.geoMu.Lock()
	geo, pw := h.geo, h.wCells
	h.geoMu.Unlock()
	_, _, subGeo := placeSubmenu(geo, pw, row, wCells, hCells)
	p, err := h.tree.m.acquire(name)
	if err != nil {
		return nil, err
	}
	sub, err := h.tree.spawn(p, name, wCells, hCells, row, subGeo)
	if err != nil {
		p.Release(false)
		return nil, err
	}
	return sub, nil
}

// Geometry returns the panel's current placement.
func (h *Handle) Geometry() wire.Geometry {
	h.geoMu.Lock()
	defer h.geoMu.Unlock()
	return h.geo
}

// shutdown asks the panel to close its menu. A live one answers by parking
// itself off-screen and sending MsgClosed, which is what hands the wire back
// (see exited) and what makes it reusable instead of dead.
//
// A menu app wedged mid-frame never reads MsgClose, so the hand-back is also
// armed on a timer: releasing without the warm flag tells the owner to kill
// it, which ends the wire and gets here the other way.
func (h *Handle) shutdown() {
	_ = h.Send(wire.Msg{Type: wire.MsgClose})
	h.timerMu.Lock()
	if h.closing == nil {
		h.closing = time.AfterFunc(parkWait, func() { h.conn.Release(false) })
	}
	h.timerMu.Unlock()
}

// yield is shutdown for a panel that stays where it is: the wire comes back
// to the caller once the menu app has let go of it.
func (h *Handle) yield() *Conn {
	heir := make(chan *Conn, 1)
	h.timerMu.Lock()
	h.heir = heir
	h.timerMu.Unlock()
	_ = h.Send(wire.Msg{Type: wire.MsgClose, Keep: true})

	timeout := time.NewTimer(yieldWait)
	defer timeout.Stop()
	select {
	case c := <-heir:
		return c
	case <-timeout.C:
	}
	h.timerMu.Lock()
	h.heir = nil
	h.timerMu.Unlock()
	select {
	case c := <-heir:
		return c // made it after all
	default:
	}
	logging.Log.Warn().Msg("menus: the open menu did not hand its panel over")
	h.conn.Release(false)
	return nil
}

// read pumps child->parent messages: lifecycle ones go to the tree,
// the rest to Messages(). The wire ends either because the panel parked
// itself (MsgClosed) or because the panel is gone; both reach the tree
// through exited.
func (h *Handle) read() {
	defer h.exited()
	defer close(h.msgs)
	for {
		var m wire.Msg
		select {
		case m = <-h.conn.out:
		case <-h.conn.gone:
			return
		}
		switch m.Type {
		case wire.MsgClosed:
			// The panel is warm again and no longer ours. Stop reading so
			// its owner can: the wire has one read cursor.
			h.warm = true
			return
		case wire.MsgFocusGained:
			h.tree.focusGained(h)
		case wire.MsgFocusLost:
			h.tree.focusLost(h)
		case wire.MsgPointerIn:
			h.tree.setInside(h, true)
		case wire.MsgPointerOut:
			h.tree.setInside(h, false)
		case wire.MsgResized:
			h.geoMu.Lock()
			if m.Geo != nil {
				h.geo = *m.Geo
			}
			if m.Cols > 0 {
				h.wCells = m.Cols
			}
			if m.Rows > 0 {
				h.hCells = m.Rows
			}
			h.geoMu.Unlock()
			h.tree.replaceBelow(h)
		default:
			if m.Type == wire.MsgSubmenuReq && m.Geo != nil && m.Geo.PPCX > 0 && m.Geo.PPCY > 0 {
				// The panel measured its own cell metrics; they beat the
				// bar-derived estimate for placing its submenu.
				h.geoMu.Lock()
				h.geo.PPCX = m.Geo.PPCX
				h.geo.PPCY = m.Geo.PPCY
				h.geoMu.Unlock()
			}
			select {
			case h.msgs <- m:
			default:
				logging.Log.Warn().Msg("menus: dropping panel message, consumer too slow")
			}
		}
	}
}

// handBack gives the wire to whoever is waiting in yield, else to the pool.
func (h *Handle) handBack() {
	h.timerMu.Lock()
	heir := h.heir
	if heir != nil && h.warm {
		heir <- h.conn
		h.timerMu.Unlock()
		return
	}
	if heir != nil {
		heir <- nil
	}
	h.timerMu.Unlock()
	h.conn.Release(h.warm)
}

// exited runs once the wire has ended: the panel is gone or parked, so the
// tree is told and the panel handed back. Nothing here reads the wire after
// read returns, which is what lets the next owner read it.
func (h *Handle) exited() {
	close(h.done)

	// The panel let go on its own, so the escalation has nothing left to do.
	h.timerMu.Lock()
	if h.closing != nil {
		h.closing.Stop()
	}
	h.timerMu.Unlock()

	h.encMu.Lock()
	h.gone = true
	h.encMu.Unlock()
	h.handBack()

	t := h.tree
	t.mu.Lock()
	isRoot := len(t.panels) > 0 && t.panels[0] == h
	t.mu.Unlock()

	t.panelExited(h)
	if isRoot {
		t.m.noteClosed(t)
	}
}
