// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"context"
	"image/color"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"go.rockorager.dev/vaxis"
)

const (
	// mapWait bounds the wait for the off-screen map to report its size.
	mapWait = 2 * time.Second
	// resizeWait bounds the wait for a resize to a target size to land.
	resizeWait = 2 * time.Second
	// syncWait bounds the terminal round trip that orders a frame before a
	// panel move.
	syncWait = 100 * time.Millisecond
)

// AppFunc is a menu's renderer: it runs on a warm panel with the
// boilerplate (vaxis, Esc/close handling, focus reporting) already wired
// up. It should consume s.Events() until the channel closes, then return.
type AppFunc func(s *Session) int

// appRegistry maps a menu Kind to its renderer. Populated by Register from
// package init()s, read by a host once it receives MsgOpen.
var appRegistry = map[string]AppFunc{}

// Register wires a menu renderer under a Kind. Call it from an init() of a
// package linked into the binary. The Kind travels in MsgOpen.
func Register(name string, app AppFunc) {
	appRegistry[name] = app
}

func appLookup(kind string) AppFunc { return appRegistry[kind] }

// Session is a menu app's handle to its panel: the vaxis screen, the
// filtered event stream and the wire channel back to the bar.
type Session struct {
	vx  *vaxis.Vaxis
	p   *katnip.Panel
	mon outputs.Monitor
	fg  color.RGBA
	out chan<- wire.Msg
	// quit closes when the host has to go: the pool stopped it or kitty
	// closed the panel
	quitCh <-chan struct{}

	events chan vaxis.Event
	msgs   chan wire.Msg
	// stop asks hostLoop to let go of the event stream; finished says it
	// has. The next menu on this panel reads those events, so the handover
	// has to be a join, not a hope.
	stop     chan struct{}
	finished chan struct{}

	// revealed guards the one-time on-screen reveal (Move) on first paint.
	// Written by the app goroutine (the sole caller of Render); hostLoop
	// reads it to know whether a placement update has anything to move.
	revealed atomic.Bool

	// keep says the next menu is coming for this panel, so it stays where it
	// is. focused is whether it has the keyboard. Both are hostLoop's until
	// finish.
	keep    bool
	focused bool

	// quit records that the host was told to go, rather than just to close
	// its menu. runHost then exits instead of parking for a next menu that
	// is never coming.
	quit atomic.Bool

	geoMu sync.Mutex
	geo   wire.Geometry

	// inset is the kitty padding set on this panel now, kept by the host
	// across the menus it runs
	inset *wire.Pad

	themeMu sync.Mutex
	theme   wire.MenuTheme
	// passive panels never get the keyboard. A menu's can stop being one,
	// so focusMu covers it together with the reconfigure that applies it.
	focusMu sync.Mutex
	passive bool
	// inside is whether the pointer is on the panel; hostLoop's
	inside  bool
	fx      *effects.Set
	painter *effects.Painter
	// this open's effect instances, see DrawThemeEffects
	fxc *effects.Instances
	// kitty is redrawing this panel every refresh, see SetTick
	tick bool
	// clear says the panel's kitty opacity is already 0 for a shader
	// backdrop; an rc round trip a frame would be wasted
	clear atomic.Bool

	szMu             sync.Mutex
	cols, rows       int
	xPixels, yPixels int
}

func (s *Session) setSize(cols, rows, xPixels, yPixels int) {
	if cols <= 0 || rows <= 0 || xPixels <= 0 || yPixels <= 0 {
		return
	}
	s.szMu.Lock()
	s.cols, s.rows = cols, rows
	s.xPixels, s.yPixels = xPixels, yPixels
	s.szMu.Unlock()
}

// MeasuredPPC returns the panel's own physical pixels-per-cell, as
// reported by its terminal — the ground truth for pixel-exact
// placement relative to this panel's rows. Zero when unknown.
func (s *Session) MeasuredPPC() (float64, float64) {
	s.szMu.Lock()
	defer s.szMu.Unlock()
	if s.cols <= 0 || s.rows <= 0 {
		return 0, 0
	}
	return float64(s.xPixels) / float64(s.cols), float64(s.yPixels) / float64(s.rows)
}

// Vx exposes the underlying vaxis instance (graphics, color queries).
func (s *Session) Vx() *vaxis.Vaxis { return s.vx }

// Window returns the drawing surface.
func (s *Session) Window() vaxis.Window { return s.vx.Window() }

// Foreground is the terminal's default foreground color, queried once
// during warm-up so apps don't pay the OSC round-trip on the open path.
func (s *Session) Foreground() color.RGBA { return s.fg }

// Theme returns the visual theme sent on MsgOpen or updated via MsgUpdate.
func (s *Session) Theme() wire.MenuTheme {
	s.themeMu.Lock()
	defer s.themeMu.Unlock()
	return s.theme
}

func (s *Session) setTheme(t wire.MenuTheme) {
	s.themeMu.Lock()
	s.theme = t
	s.themeMu.Unlock()
}

// DrawEffects writes shader strip entries for this menu panel and reports whether
// an animation frame tick is needed.
func (s *Session) DrawEffects(entries []effects.Entry) bool {
	if s.painter == nil {
		return false
	}
	return s.painter.Draw(entries)
}

// SetTick has kitty redraw this panel every refresh while an [Animated]
// effect is on it. its strip can stop changing, and then nothing else wakes
// kitty.
func (s *Session) SetTick(on bool) {
	on = on && s.fx.Ticks() && !effects.Paused()
	if on == s.tick {
		return
	}
	ev := effects.TickOff
	if on {
		ev = effects.TickOn
	}
	// a failed event is not retried, that would be a warning every frame
	s.tick = on
	if err := s.p.Event(ev); err != nil {
		logging.Log.Warn().Msgf("menus: shader event: %v", err)
	}
}

// SetBackdrop toggles per-pixel shader background alpha on this panel.
func (s *Session) SetBackdrop(active bool, alpha float64) {
	if s.painter != nil {
		s.painter.SetBackdrop(active, alpha)
	}
	if active && !s.clear.Swap(true) {
		_ = s.p.SetOpacity(0)
	}
}

// Render flushes the current frame. The first call also reveals the
// panel: it was rendered off-screen at its target size, so a single
// panel-reconfigure slides it on-screen already sized and painted (no
// blank flash) and grants it keyboard focus, unless it was only hovered.
func (s *Session) Render() {
	s.vx.Render()
	if !s.revealed.Load() {
		s.sync()
		s.revealed.Store(true)
		// Reveal at the bar's clamped position. The bar computed it with
		// correct on-screen cell metrics; the spare measured itself while
		// parked off-screen (a different/absent output scale), so its own
		// metrics must not re-clamp the placement here. The true on-screen
		// metrics are recorded by hostLoop from the resize this move
		// triggers, in time for submenu placement.
		geo := s.Geometry()
		s.reveal(geo.PanelX, geo.PanelY)
	}
}

// sync waits until kitty has parsed everything written so far. Panel moves
// go over the rc socket and frames over the terminal, so without this a move
// can overtake the frame it was meant to follow.
func (s *Session) sync() {
	ctx, cancel := context.WithTimeout(context.Background(), syncWait)
	defer cancel()
	s.vx.QueryForegroundContext(ctx)
}

// reveal slides the panel on-screen to (x,y) and switches it to exclusive
// keyboard focus in one reconfigure. Spares idle off-screen with a
// non-grabbing focus policy (so they never steal the user's keyboard);
// revealing grants focus, so a warmed menu behaves exactly like one opened
// exclusive.
func (s *Session) reveal(x, y int) {
	s.focusMu.Lock()
	defer s.focusMu.Unlock()
	focus := katnip.FocusExclusive
	if s.passive {
		focus = katnip.FocusNotAllowed
	}
	err := s.p.Configure(katnip.WithPosition(x, y), katnip.WithLayer(katnip.LayerOverlay), katnip.WithFocus(focus))
	if err != nil {
		logging.Log.Warn().Msgf("menus: reveal failed: %v", err)
	}
}

// takeKeyboard gives a passive panel the keyboard. One still off-screen gets
// it from its reveal.
func (s *Session) takeKeyboard() {
	s.focusMu.Lock()
	defer s.focusMu.Unlock()
	if !s.passive {
		return
	}
	s.passive = false
	if !s.revealed.Load() {
		return
	}
	if err := s.p.Configure(katnip.WithFocus(katnip.FocusExclusive)); err != nil {
		logging.Log.Warn().Msgf("menus: taking the keyboard failed: %v", err)
	}
}

// trackPointer tells the bar when the pointer comes onto the panel or leaves
// it. A drag that wanders off still belongs to the panel.
func (s *Session) trackPointer(ev vaxis.Mouse) {
	in := true
	switch {
	case ev.EventType == vaxis.EventLeave:
		in = false
	case ev.Outside && ev.EventType == vaxis.EventMotion && ev.Button != vaxis.MouseNoButton:
		return
	case ev.Outside:
		in = false
	}
	if in == s.inside {
		return
	}
	s.inside = in
	t := wire.MsgPointerOut
	if in {
		t = wire.MsgPointerIn
	}
	_ = s.Send(wire.Msg{Type: t})
}

// finish stops the host loop and waits for it to hand the event stream back.
func (s *Session) finish() {
	close(s.stop)
	<-s.finished
}

// stow moves the panel off every monitor and makes it see-through, in case it
// ends up on one anyway. every open sets the opacity again.
func stow(p *katnip.Panel, mon outputs.Monitor) {
	err := p.Configure(katnip.WithPosition(parkX(mon), 0), katnip.WithLayer(katnip.LayerTop), katnip.WithFocus(katnip.FocusNotAllowed))
	if err != nil {
		logging.Log.Warn().Msgf("menus: parking failed: %v", err)
	}
	_ = p.SetOpacity(0)
}

// park puts the panel back where a spare lives: off-screen past every
// monitor, at the warm size, with the keyboard released. The exact
// inverse of reveal, and what makes a closed menu reusable instead of dead.
func (s *Session) park() {
	stow(s.p, s.mon)

	// Only now is it safe to blank the screen: the panel is off it, so the
	// last frame the user saw was the menu rather than an empty box.
	if s.painter != nil {
		s.painter.SetBackdrop(false, 1.0)
		s.painter.Draw(nil)
	}
	s.vx.Window().Clear()
	s.vx.Render()
	drainEvents(s.vx)

	unpadded := false
	if s.inset != nil && s.inset.HasPx() {
		setInset(s.p, wire.Pad{})
		*s.inset, unpadded = wire.Pad{}, true
	}
	if c, r := s.vx.Window().Size(); unpadded || c != warmCols || r != warmRows {
		_ = s.p.Resize(warmCols, warmRows)
		if ev, ok := awaitResize(s.vx, s.p, s.quitCh, warmCols, warmRows, mapWait); ok {
			s.vx.Resize(ev)
		}
	}
}

// hold empties the panel for the next menu but leaves it where it is, with
// the keyboard if it had it. Empty, because kitty stretches old images over a resize.
func (s *Session) hold() {
	if s.painter != nil {
		s.painter.SetBackdrop(false, 1.0)
		s.painter.Draw(nil)
	}
	s.vx.Window().Clear()
	s.vx.Render()
	s.sync()
	drainEvents(s.vx)
}

// takeOver moves a held panel to this session's place at cols x rows, in one
// reconfigure, and reports whether its size changes.
func (s *Session) takeOver(cols, rows int, wasPassive bool) bool {
	s.revealed.Store(true)
	geo := s.Geometry()
	opts := []katnip.Option{katnip.WithPosition(geo.PanelX, geo.PanelY)}
	if s.passive != wasPassive {
		focus := katnip.FocusExclusive
		if s.passive {
			focus = katnip.FocusNotAllowed
		}
		opts = append(opts, katnip.WithFocus(focus))
	}
	if c, r := s.vx.Window().Size(); c == cols && r == rows && !s.insetStale() {
		_ = s.p.Configure(opts...)
		return false
	}
	s.sizePanel(cols, rows, opts...)
	return true
}

// Events streams input and screen events. The channel closes when the
// menu must exit (Esc, a close message from the bar); return from the
// app when that happens. Esc and focus events are handled by the host
// and never appear here.
func (s *Session) Events() <-chan vaxis.Event { return s.events }

// Messages streams non-lifecycle wire messages from the bar (e.g. item
// updates). Apps that don't consume it lose messages rather than
// wedging the host.
func (s *Session) Messages() <-chan wire.Msg { return s.msgs }

// Send delivers a message to the menu's owner.
func (s *Session) Send(m wire.Msg) error {
	select {
	case s.out <- m:
		return nil
	case <-s.quitCh:
		return errGone
	}
}

// Geometry returns the placement data shipped by the bar, for
// child-side re-clamping.
func (s *Session) Geometry() wire.Geometry {
	s.geoMu.Lock()
	defer s.geoMu.Unlock()
	return s.geo
}

func (s *Session) setGeometry(g wire.Geometry) {
	s.geoMu.Lock()
	s.geo = g
	s.geoMu.Unlock()
}

// screenGeo is the geometry by this panel's own cells.
func (s *Session) screenGeo() wire.Geometry {
	geo := s.Geometry()
	if x, _ := s.MeasuredPPC(); x > 0 {
		geo.PPCX = x
	}
	return geo
}

// place recomputes where this panel belongs at cols x rows by re-running
// the placement it was opened with, rather than clamping wherever it
// happens to sit: a clamp is a no-op whenever the panel still fits, so a
// menu that shrank would keep the position its widest content forced on
// it, and a submenu flipped to its parent's left would hold its left edge
// still while the edge that has to stay flush is the right one.
//
// It reports whether the result differs from the current placement.
func (s *Session) place(cols, rows int) (int, int, wire.Geometry, bool) {
	geo := s.Geometry()
	if geo.MonW <= 0 || geo.Scale <= 0 {
		return geo.PanelX, geo.PanelY, geo, false
	}

	var x, y int
	if geo.IsSub() {
		// Re-run the bar's own arithmetic, on the metrics it used. A
		// submenu's x is the parent's width away from the parent's left
		// edge, and this panel's measurement describes this panel's
		// surface: folding it into a parent-sized span puts the submenu
		// a fraction of a cell out per parent cell, which is what pulled
		// it over the edge it is supposed to sit flush against.
		parent := geo
		parent.PanelX, parent.PanelY = geo.ParentX, geo.ParentY
		x, y, _ = placeSubmenu(parent, geo.ParentW, geo.Row, cols, rows)
	} else {
		// A root is placed against a click rather than another panel, so
		// the only span measured here is this panel's own box, and its
		// own metrics are the ground truth for that — the bar's estimate
		// was made with the bar's font, not the panel's pinned one.
		m := geo
		if mx, my := s.MeasuredPPC(); mx > 0 && my > 0 {
			m.PPCX, m.PPCY = mx, my
		}
		x, y = clampAt(m.AnchorX, m.AnchorY, cols, rows, m)
	}
	return x, y, geo, x != geo.PanelX || y != geo.PanelY
}

func (s *Session) applyMove(x, y int, geo wire.Geometry, cols, rows int) {
	_ = s.p.Move(x, y)
	geo.PanelX, geo.PanelY = x, y
	s.setGeometry(geo)
	_ = s.Send(wire.Msg{Type: wire.MsgResized, Cols: cols, Rows: rows, Geo: &geo})
}

// Resize grows or shrinks the panel to cols x rows, re-placing it first if
// the new size belongs somewhere else. It never gets wider than the monitor.
// It reports the resulting placement
// back to the bar so submenu math stays accurate.
func (s *Session) Resize(cols, rows int) {
	if most := fitCells(s.screenGeo()); most > 0 {
		cols = min(cols, most)
	}
	x, y, geo, moved := s.place(cols, rows)
	if moved {
		_ = s.p.Move(x, y)
		geo.PanelX, geo.PanelY = x, y
		s.setGeometry(geo)
	}
	s.sizePanel(cols, rows)
	_ = s.Send(wire.Msg{Type: wire.MsgResized, Cols: cols, Rows: rows, Geo: &geo})
}

// sizePanel sizes the panel to cols x rows of cells plus the px inset its
// geometry asks for, which kitty pads around the cells. extra goes into the
// same reconfigure.
func (s *Session) sizePanel(cols, rows int, extra ...katnip.Option) {
	geo := s.Geometry()
	in := pxInset(geo.Inset)
	if s.inset != nil && *s.inset != in {
		setInset(s.p, in)
		*s.inset = in
	}
	if !in.HasPx() {
		_ = s.p.Configure(append(extra, katnip.WithColumns(cols), katnip.WithLines(rows))...)
		return
	}
	ppcX, ppcY := s.MeasuredPPC()
	if ppcX <= 0 || ppcY <= 0 {
		ppcX, ppcY = geo.PPCX, geo.PPCY
	}
	f := geo.Scale
	if f <= 0 {
		f = 1
	}
	w := cellsToLogical(cols, ppcX, f) + in.PxLeft + in.PxRight
	h := cellsToLogical(rows, ppcY, f) + in.PxTop + in.PxBottom
	if f != math.Trunc(f) {
		// kitty rounds the padding at fractional scales; a px of slack
		// keeps that from costing a column
		w, h = w+1, h+1
	}
	_ = s.p.Configure(append(extra, katnip.WithPixelSize(w, h))...)
}

// insetStale reports whether the panel's kitty padding is not the one its
// geometry asks for.
func (s *Session) insetStale() bool {
	return s.inset != nil && *s.inset != pxInset(s.Geometry().Inset)
}

// pxInset keeps only the px sides, the part kitty pads.
func pxInset(p wire.Pad) wire.Pad {
	return wire.Pad{PxTop: p.PxTop, PxRight: p.PxRight, PxBottom: p.PxBottom, PxLeft: p.PxLeft}
}

// setInset sets kitty's padding on p. kitty takes pt: 0.75 pt per logical
// px at 96 dpi.
func setInset(p *katnip.Panel, in wire.Pad) {
	pt := func(v int) float64 { return float64(max(v, 0)) * 0.75 }
	_ = p.SetSpacing(katnip.PadTop(pt(in.PxTop)), katnip.PadRight(pt(in.PxRight)),
		katnip.PadBottom(pt(in.PxBottom)), katnip.PadLeft(pt(in.PxLeft)))
}

// Reposition re-places the panel without resizing it. The root menu is
// spawned at its final cell size, so Resize never fires to correct an
// initial placement made with the bar's (possibly mismatched) cell
// metrics; the child calls this once it knows its true size.
func (s *Session) Reposition(cols, rows int) {
	if s.insetStale() {
		s.Resize(cols, rows)
		return
	}
	if x, y, geo, moved := s.place(cols, rows); moved {
		s.applyMove(x, y, geo, cols, rows)
	}
}

// runHost is the generic menu host: a long-lived panel that warms up
// (mapped off-screen), waits to be assigned a menu, sizes itself to the
// target, then runs the chosen renderer. The panel, the vaxis handshake and
// the foreground query are all paid before MsgOpen, and paid once: a closed
// menu parks itself and waits for the next one.
//
// in carries the owner's messages, out the host's; quit closes when the host
// has to go.
func runHost(p *katnip.Panel, mon outputs.Monitor, fxDir string, in <-chan wire.Msg, out chan<- wire.Msg, quit <-chan struct{}) int {
	vx, err := vaxis.New(vaxis.Options{
		WithTTY:         p.TTYName(),
		NoSignals:       true,
		EnableSGRPixels: true,
		// pawbar opened this panel itself. The keyboard protocol stays:
		// menus read arrows, j/k, Enter and Esc, and rely on EventPress.
		KittyOnly: true,
	})
	if err != nil {
		logging.Log.Warn().Msgf("menus: starting a panel host: %v", err)
		return 1
	}
	defer vx.Close()

	fg := queryForeground(vx)

	var fx *effects.Set
	var painter *effects.Painter
	if fxDir != "" {
		if loaded, err := effects.Load(fxDir); err == nil {
			if err := p.Event(effects.Event); err == nil {
				fx = loaded
				painter = effects.NewPainter(vx, fx)
			} else {
				logging.Log.Warn().Msgf("menus: shader event: %v", err)
			}
		} else {
			logging.Log.Warn().Msgf("menus: shaders: %v", err)
		}
	}

	send := func(m wire.Msg) bool {
		select {
		case out <- m:
			return true
		case <-quit:
			return false
		}
	}

	// WARM: map off-screen so the map round-trip is paid before any menu
	// opens, then wait for the panel to SETTLE at its warm size. A freshly
	// mapped panel first reports a transient default at the wrong output
	// scale and only then settles to its configured size at the real scale;
	// announcing readiness before the settle would let a menu render at the
	// wrong metrics (wrong column count, wrapped rows on reveal).
	_ = p.SetOpacity(0)
	if err := p.Show(); err != nil {
		logging.Log.Warn().Msgf("menus: mapping a spare: %v", err)
		return 1
	}
	if r, ok := awaitResize(vx, p, quit, warmCols, warmRows, mapWait); ok {
		vx.Resize(r) // so Size() and the buffers track the real size
	}
	if !send(wire.Msg{Type: wire.MsgReady}) {
		return 0
	}

	var inset wire.Pad
	// the menu whose panel the next one takes over in place, nil when parked
	var held *Session
	// One menu per turn round this loop. Everything expensive is per panel
	// and outlives any one menu, so a closed menu parks itself and waits for
	// the next one instead of being closed and reopened.
	for {
		// Idle until a bar assigns this spare a menu. Drain vaxis events so
		// a long-idle spare never wedges vaxis on a full event buffer.
		open, ok := waitOpen(vx, in, quit, func() { stow(p, mon) })
		if !ok {
			return 0
		}

		s := &Session{
			inset:    &inset,
			vx:       vx,
			p:        p,
			mon:      mon,
			fg:       fg,
			fx:       fx,
			painter:  painter,
			out:      out,
			quitCh:   quit,
			passive:  open.Passive,
			events:   make(chan vaxis.Event, 32),
			msgs:     make(chan wire.Msg, 16),
			stop:     make(chan struct{}),
			finished: make(chan struct{}),
		}
		if open.Geo != nil {
			s.geo = *open.Geo
		}
		if open.Theme != nil {
			s.setTheme(*open.Theme)
		}
		if fx != nil {
			fx.Theme = s.effectColor()
		}
		if held != nil {
			s.focused = held.focused
		}
		if held == nil || held.clear.Load() || surfaceOf(held.Theme()) != surfaceOf(s.Theme()) {
			applyMenuSurface(p, s.Theme())
		}
		// Seed the panel's measured cell metrics from the settled size. The
		// spare is pinned to its output, so it is already at the on-screen
		// scale even while parked; revealing it fires no resize event, so
		// submenu row alignment must take real pixels-per-cell from here, not
		// the bar's estimate.
		{
			ws := vx.Size()
			s.setSize(ws.Cols, ws.Rows, ws.XPixel, ws.YPixel)
		}

		// Size to the target while still off-screen (at the settled real
		// scale), so the app draws at the final size. Skip when already the
		// right size, since no resize event would fire to wait for.
		if open.Cols > 0 && open.Rows > 0 {
			resizing := false
			if held != nil {
				resizing = s.takeOver(open.Cols, open.Rows, held.passive)
			} else if c, r := vx.Window().Size(); c != open.Cols || r != open.Rows || s.insetStale() {
				s.sizePanel(open.Cols, open.Rows)
				resizing = true
			}
			if resizing {
				if ev, ok := awaitResize(vx, p, quit, open.Cols, open.Rows, resizeWait); ok {
					vx.Resize(ev) // update vaxis size before the app draws
					s.setSize(ev.Cols, ev.Rows, ev.XPixel, ev.YPixel)
				}
			}
		}
		// Discard any trailing resize events so the app's first draw is real
		// content (which triggers the on-screen reveal), not an empty frame.
		drainEvents(vx)

		if open.Kind == ttyKind {
			s.lend(in)
			return 0
		}
		app := appLookup(open.Kind)
		if app == nil {
			logging.Log.Error().Msgf("menus: unknown menu kind %q", open.Kind)
			return 1
		}

		go s.hostLoop(vx, in)
		code := app(s)
		// the panel is parked for the next menu, which may not animate
		s.SetTick(false)
		s.finish()
		if s.quit.Load() {
			// Not a menu close: the host is going, so there is nothing to
			// park for and nobody left to tell.
			return code
		}
		if s.keep && s.revealed.Load() {
			s.hold()
			held = s
		} else {
			s.park()
			held = nil
		}
		// The owner reads this and lets go; the pool takes it back from there.
		if !send(wire.Msg{Type: wire.MsgClosed}) {
			return code
		}
	}
}

// hostLoop is the per-menu boilerplate: it is the only sender on s.events
// and the only party that closes it; the app exits by draining the closed
// channel. Esc and focus events are handled here and never reach the app.
func (s *Session) hostLoop(vx *vaxis.Vaxis, ctrl <-chan wire.Msg) {
	defer close(s.finished)
	defer close(s.events)
	if s.focused {
		// taken over with the keyboard, so no FocusIn is coming
		_ = s.Send(wire.Msg{Type: wire.MsgFocusGained})
	}
	paused := effects.PauseChanged()
	for {
		select {
		case <-s.stop:
			return
		case <-paused:
			paused = effects.PauseChanged()
			select {
			case s.events <- vaxis.Redraw{}:
			case <-s.stop:
				return
			}
		case ev := <-vx.Events():
			switch ev := ev.(type) {
			case vaxis.Resize:
				vx.Resize(ev) // keep vaxis size/buffers in sync before the app redraws
				s.setSize(ev.Cols, ev.Rows, ev.XPixel, ev.YPixel)
			case vaxis.Key:
				if ev.EventType == vaxis.EventPress && ev.Keycode == vaxis.KeyEsc {
					return
				}
			case vaxis.Mouse:
				s.trackPointer(ev)
			case vaxis.FocusIn:
				s.focused = true
				_ = s.Send(wire.Msg{Type: wire.MsgFocusGained})
				continue
			case vaxis.FocusOut:
				// Only report after a real focus: compositors can emit a
				// spurious FocusOut at map time, which would otherwise
				// close the menu as it opens.
				if s.focused {
					_ = s.Send(wire.Msg{Type: wire.MsgFocusLost})
				}
				continue
			case vaxis.QuitEvent:
				// The terminal is gone. Nothing can be drawn again.
				s.quit.Store(true)
				return
			}
			select {
			case s.events <- ev:
			case <-s.stop:
				return
			}
		case <-s.quitCh:
			s.quit.Store(true)
			return
		case m := <-ctrl:
			if m.Type == wire.MsgClose {
				s.keep = m.Keep
				return
			}
			if m.Type == wire.MsgFocus {
				s.takeKeyboard()
				continue
			}
			if m.Geo != nil {
				oldGeo := s.Geometry()
				s.setGeometry(*m.Geo)
				if m.Type == wire.MsgUpdate && s.revealed.Load() &&
					(m.Geo.PanelX != oldGeo.PanelX || m.Geo.PanelY != oldGeo.PanelY) {
					_ = s.p.Move(m.Geo.PanelX, m.Geo.PanelY)
				}
			}
			if m.Theme != nil && m.Type == wire.MsgUpdate {
				s.setTheme(*m.Theme)
				applyMenuSurface(s.p, *m.Theme)
				s.clear.Store(false)
			}
			if m.Type == wire.MsgPlace {
				// What this panel hangs off moved or changed width, so the
				// bar re-ran the placement for us. Lifecycle, not content:
				// the menu app never sees it. A panel still off-screen needs
				// no move — its reveal reads the geometry just stored.
				if m.Geo != nil && s.revealed.Load() {
					_ = s.p.Move(m.Geo.PanelX, m.Geo.PanelY)
				}
				continue
			}
			select {
			case s.msgs <- m:
			default:
			}
		}
	}
}

// awaitResize consumes vaxis events until a Resize (matching cols x rows,
// or any when cols == 0) arrives, or the timeout elapses. Used only in the
// single-consumer warm/resize phases, before hostLoop takes over vx.Events.
func awaitResize(vx *vaxis.Vaxis, p *katnip.Panel, quit <-chan struct{}, cols, rows int, timeout time.Duration) (vaxis.Resize, bool) {
	deadline := time.After(timeout)
	for {
		select {
		// a panel going away never resizes
		case <-quit:
			return vaxis.Resize{}, false
		case <-p.Done():
			return vaxis.Resize{}, false
		case ev := <-vx.Events():
			if r, ok := ev.(vaxis.Resize); ok {
				if cols == 0 || (r.Cols == cols && r.Rows == rows) {
					return r, true
				}
			}
		case <-deadline:
			return vaxis.Resize{}, false
		}
	}
}

// waitOpen blocks until the owner sends MsgOpen, draining vaxis events in
// the meantime so an idle spare never stalls vaxis. Returns false once the
// host has to go, MsgClose arrives, or the terminal quits.
func waitOpen(vx *vaxis.Vaxis, ctrl <-chan wire.Msg, quit <-chan struct{}, stow func()) (wire.Msg, bool) {
	for {
		select {
		case ev := <-vx.Events():
			if _, ok := ev.(vaxis.QuitEvent); ok {
				return wire.Msg{}, false
			}
			// anything else is noise while idle/off-screen
		case <-quit:
			return wire.Msg{}, false
		case m := <-ctrl:
			if m.Type == wire.MsgClose && !m.Keep {
				return wire.Msg{}, false
			}
			if m.Type == wire.MsgHide {
				stow()
			}
			if m.Type == wire.MsgOpen {
				return m, true
			}
		}
	}
}

func drainEvents(vx *vaxis.Vaxis) {
	for {
		select {
		case <-vx.Events():
		default:
			return
		}
	}
}

func queryForeground(vx *vaxis.Vaxis) color.RGBA {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	rgb := vx.QueryForegroundContext(ctx).Params()
	if len(rgb) != 3 {
		return color.RGBA{255, 255, 255, 255}
	}
	return color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}
}

// surface is the part of a theme applyMenuSurface sets.
type surface struct {
	hasOpacity, hasBg, hasFg bool
	opacity                  float64
	bg, fg                   uint32
}

func surfaceOf(t wire.MenuTheme) surface {
	return surface{t.HasOpacity, t.HasBg, t.HasFg, t.Opacity, t.Bg, t.Fg}
}

func applyMenuSurface(p *katnip.Panel, t wire.MenuTheme) {
	if t.HasOpacity {
		_ = p.SetOpacity(t.Opacity)
	} else {
		_ = p.SetOpacity(1.0)
	}
	// nil goes back to kitty.conf's color, or a warm panel keeps whatever
	// the last menu or tooltip painted it
	cols := map[string]color.Color{"background": nil, "foreground": nil}
	if t.HasBg {
		cols["background"] = rgb(t.Bg)
	}
	if t.HasFg {
		cols["foreground"] = rgb(t.Fg)
	}
	_ = p.SetColors(cols)
}

// rgb unpacks a 0xRRGGBB color.
func rgb(c uint32) color.Color {
	return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}
}
