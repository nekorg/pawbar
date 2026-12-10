// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"fmt"
	"image/color"
	"io"
	l "log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"go.rockorager.dev/vaxis"
)

// hostInstance is the single katnip re-exec identity every menu panel runs
// as. The concrete renderer is chosen per-open from the MsgOpen Kind, not
// from the process identity, so one warm panel can serve any menu.
const hostInstance = "pawpanel"

const (
	// mapWait bounds the wait for the off-screen map to report its size.
	mapWait = 2 * time.Second
	// resizeWait bounds the wait for a resize to a target size to land.
	resizeWait = 2 * time.Second
)

// AppFunc is the child-side entry point of a menu: it runs inside the
// menu's kitty process with the boilerplate (vaxis, wire decoding,
// Esc/close handling, focus reporting) already wired up. It should
// consume s.Events() until the channel closes, then return.
type AppFunc func(s *Session) int

// appRegistry maps a menu Kind to its renderer. Populated by Register from
// package init()s; read by the host after it receives MsgOpen (well after
// all init()s, so cross-package registration order does not matter).
var appRegistry = map[string]AppFunc{}

// Register wires a menu renderer under a Kind. Call it from an init() of a
// package linked into the binary. The Kind travels in MsgOpen; it is no
// longer a katnip identity.
func Register(name string, app AppFunc) {
	appRegistry[name] = app
}

func appLookup(kind string) AppFunc { return appRegistry[kind] }

// RegisterHost wires the single generic menu-host identity into katnip's
// re-exec dispatch. Call it once, from the top-level command's init AFTER
// every Register call, so appRegistry is fully populated before a
// re-exec'd host dispatches on Kind (a matching katnip identity runs its
// handler during init and never returns, halting later init()s).
func RegisterHost() {
	katnip.RegisterFunc(hostInstance, func(k *katnip.Kitty, rw io.ReadWriter) int {
		logging.SetupFileOnly(hostInstance)
		return runHost(k, rw)
	})
	katnip.RegisterFunc(catcherInstance, func(k *katnip.Kitty, rw io.ReadWriter) int {
		logging.SetupFileOnly(catcherInstance)
		return runCatcher(k, rw)
	})
}

// Session is a menu app's handle to its panel: the vaxis screen, the
// filtered event stream and the wire channel back to the bar.
type Session struct {
	vx    *vaxis.Vaxis
	k     *katnip.Kitty
	fg    color.RGBA
	enc   *cbor.Encoder
	encMu sync.Mutex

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

	// quit records that this process was told to go, rather than just to
	// close its menu: the terminal quit, or the wire ended. runHost then
	// exits instead of parking for a next menu that is never coming.
	quit atomic.Bool

	geoMu sync.Mutex
	geo   wire.Geometry

	themeMu sync.Mutex
	theme   wire.MenuTheme
	passive bool
	fx      *effects.Set
	painter *effects.Painter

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

// Effects returns the loaded shader set for this menu host, or nil when shaders are off.
func (s *Session) Effects() *effects.Set { return s.fx }

// DrawEffects writes shader strip entries for this menu panel and reports whether
// an animation frame tick is needed.
func (s *Session) DrawEffects(entries []effects.Entry) bool {
	if s.painter == nil {
		return false
	}
	return s.painter.Draw(entries)
}

// SetBackdrop toggles per-pixel shader background alpha on this panel.
func (s *Session) SetBackdrop(active bool, alpha float64) {
	if s.painter != nil {
		s.painter.SetBackdrop(active, alpha)
	}
	if active {
		_ = s.k.SetOpacity(0.0)
	}
}

// Render flushes the current frame. The first call also reveals the
// panel: it was rendered off-screen at its target size, so a single
// panel-reconfigure slides it on-screen already sized and painted (no
// blank flash) and grants it keyboard focus.
func (s *Session) Render() {
	s.vx.Render()
	if !s.revealed.Load() {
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

// reveal slides the panel on-screen to (x,y) and switches it to exclusive
// keyboard focus in one panel-reconfigure. Spares idle off-screen with a
// non-grabbing focus policy (so they never steal the user's keyboard);
// revealing grants focus, so a warmed menu behaves exactly like one
// spawned exclusive. Uses kitty's resize-os-window os-panel action
// directly (katnip exposes no focus-policy helper yet).
func (s *Session) reveal(x, y int) {
	focus := "focus-policy=exclusive"
	if s.passive {
		focus = "focus-policy=not-allowed"
	}
	err := s.k.Dispatch("resize-os-window", map[string]any{
		"action":      "os-panel",
		"incremental": true,
		"os_panel": []string{
			fmt.Sprintf("margin-left=%d", x),
			fmt.Sprintf("margin-top=%d", y),
			"layer=overlay",
			focus,
		},
	})
	if err != nil {
		logging.Log.Warn().Msgf("menus: reveal failed: %v", err)
		s.k.Move(x, y) // fall back to at least moving on-screen
	}
}

// finish stops the host loop and waits for it to hand the event stream back.
func (s *Session) finish() {
	close(s.stop)
	<-s.finished
}

// park puts the panel back where a spare lives: off-screen past its output's
// right edge, at the warm size, with the keyboard released. The exact
// inverse of reveal, and what makes a closed menu reusable instead of dead.
func (s *Session) park() {
	x := offScreenMargin
	if mon, ok := monitor.Info(); ok && mon.ScaledWidth > 0 {
		x = mon.ScaledWidth + offScreenMargin
	}
	err := s.k.Dispatch("resize-os-window", map[string]any{
		"action":      "os-panel",
		"incremental": true,
		"os_panel": []string{
			fmt.Sprintf("margin-left=%d", x),
			"margin-top=0",
			"layer=top",
			"focus-policy=not-allowed",
		},
	})
	if err != nil {
		logging.Log.Warn().Msgf("menus: parking failed: %v", err)
		s.k.Move(x, 0)
	}

	// Only now is it safe to blank the screen: the panel is off it, so the
	// last frame the user saw was the menu rather than an empty box.
	if s.painter != nil {
		s.painter.SetBackdrop(false, 1.0)
		s.painter.Draw(nil)
	}
	s.vx.Window().Clear()
	s.vx.Render()
	drainEvents(s.vx)

	if c, r := s.vx.Window().Size(); c != warmCols || r != warmRows {
		s.k.Resize(warmCols, warmRows)
		if ev, ok := awaitResize(s.vx, warmCols, warmRows, mapWait); ok {
			s.vx.Resize(ev)
		}
	}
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

// Send delivers a message to the bar process.
func (s *Session) Send(m wire.Msg) error {
	if s.enc == nil {
		return errors.New("menus: no wire channel")
	}
	s.encMu.Lock()
	defer s.encMu.Unlock()
	return s.enc.Encode(m)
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
	s.k.Move(x, y)
	geo.PanelX, geo.PanelY = x, y
	s.setGeometry(geo)
	s.Send(wire.Msg{Type: wire.MsgResized, Cols: cols, Rows: rows, Geo: &geo})
}

// Resize grows or shrinks the panel to cols x rows, re-placing it first if
// the new size belongs somewhere else. It reports the resulting placement
// back to the bar so submenu math stays accurate.
func (s *Session) Resize(cols, rows int) {
	x, y, geo, moved := s.place(cols, rows)
	if moved {
		s.k.Move(x, y)
		geo.PanelX, geo.PanelY = x, y
		s.setGeometry(geo)
	}
	s.k.Resize(cols, rows)
	s.Send(wire.Msg{Type: wire.MsgResized, Cols: cols, Rows: rows, Geo: &geo})
}

// Reposition re-places the panel without resizing it. The root menu is
// spawned at its final cell size, so Resize never fires to correct an
// initial placement made with the bar's (possibly mismatched) cell
// metrics; the child calls this once it knows its true size.
func (s *Session) Reposition(cols, rows int) {
	if x, y, geo, moved := s.place(cols, rows); moved {
		s.applyMove(x, y, geo, cols, rows)
	}
}

// runHost is the generic menu host: one long-lived process that warms up
// (mapped off-screen), waits to be assigned a menu, sizes itself to the
// target, then runs the chosen renderer. The expensive kitty spawn, vaxis
// handshake and foreground query are all paid before MsgOpen, and they are
// paid once: a closed menu parks itself and waits for the next one.
func runHost(k *katnip.Kitty, rw io.ReadWriter) int {
	l.SetOutput(io.Discard)

	vx, err := vaxis.New(vaxis.Options{
		WithTTY:         os.Stdout.Name(),
		EnableSGRPixels: true,
		// the host spawns this kitty itself. The keyboard protocol stays:
		// menus read arrows, j/k, Enter and Esc, and rely on EventPress.
		KittyOnly: true,
	})
	if err != nil {
		return 1
	}
	defer vx.Close()

	// The panel drives kitty over its own terminal, so the escape
	// sequences have to go through vaxis rather than around it: a raw
	// write to stdout can land inside a frame.
	k.SetWriter(vx.ControlWriter())

	fg := queryForeground(vx)

	var fx *effects.Set
	var painter *effects.Painter
	if dir := os.Getenv(effects.Env); dir != "" {
		if loaded, err := effects.Load(dir); err == nil {
			if err := k.ShaderEvent(effects.Event); err == nil {
				fx = loaded
				painter = effects.NewPainter(vx, fx)
			} else {
				logging.Log.Warn().Msgf("menus: shader event: %v", err)
			}
		} else {
			logging.Log.Warn().Msgf("menus: shaders: %v", err)
		}
	}

	var enc *cbor.Encoder
	ctrl := make(chan wire.Msg, 16)
	if rw != nil {
		enc = cbor.NewEncoder(rw)
		go func() {
			defer close(ctrl)
			dec := cbor.NewDecoder(rw)
			for {
				var m wire.Msg
				if err := dec.Decode(&m); err != nil {
					return
				}
				ctrl <- m
			}
		}()
	}

	// WARM: map off-screen so the map round-trip is paid before any menu
	// opens, then wait for the panel to SETTLE at its spawn size. A freshly
	// mapped panel first reports a transient default at the wrong output
	// scale and only then settles to its configured size at the real scale;
	// announcing readiness before the settle would let a menu render at the
	// wrong metrics (wrong column count -> wrapped rows on reveal).
	k.Show()
	if r, ok := awaitResize(vx, warmCols, warmRows, mapWait); ok {
		vx.Resize(r) // apply to vaxis so Size()/buffers track the real size
	}
	if enc != nil {
		_ = enc.Encode(wire.Msg{Type: wire.MsgReady})
	}

	// One menu per turn round this loop. Everything expensive (the kitty
	// process, vaxis, the foreground query) is per-process and outlives any
	// one menu, so a closed menu parks itself and waits for the next one
	// instead of dying and being respawned.
	for {
		// Idle until the bar assigns this spare a menu. Drain vaxis events so
		// a long-idle spare never wedges vaxis on a full event buffer.
		open, ok := waitOpen(vx, ctrl)
		if !ok {
			return 0
		}

		s := &Session{
			vx:       vx,
			k:        k,
			fg:       fg,
			fx:       fx,
			painter:  painter,
			enc:      enc,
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
		applyMenuSurface(k, s.Theme())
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
		// right size (a menu that happens to match the spawn size), since no
		// resize event would fire to wait for.
		if open.Cols > 0 && open.Rows > 0 {
			if c, r := vx.Window().Size(); c != open.Cols || r != open.Rows {
				k.Resize(open.Cols, open.Rows)
				if ev, ok := awaitResize(vx, open.Cols, open.Rows, resizeWait); ok {
					vx.Resize(ev) // update vaxis size before the app draws
					s.setSize(ev.Cols, ev.Rows, ev.XPixel, ev.YPixel)
				}
			}
		}
		// Discard any trailing resize events so the app's first draw is real
		// content (which triggers the on-screen reveal), not an empty frame.
		drainEvents(vx)

		app := appLookup(open.Kind)
		if app == nil {
			logging.Log.Error().Msgf("menus: unknown menu kind %q", open.Kind)
			return 1
		}

		go s.hostLoop(vx, ctrl)
		code := app(s)
		if enc == nil {
			// Nothing to hand the panel back to, so there is no point
			// keeping it warm.
			return code
		}
		s.finish()
		if s.quit.Load() {
			// Not a menu close: the terminal or the wire is gone, so there
			// is nothing to park for and nobody left to tell.
			return code
		}
		s.park()
		// The bar reads this and lets go of the wire; whoever owns the panel
		// takes it back from there.
		_ = enc.Encode(wire.Msg{Type: wire.MsgClosed})
	}
}

// hostLoop is the per-menu boilerplate: it is the only sender on s.events
// and the only party that closes it; the app exits by draining the closed
// channel. Esc and focus events are handled here and never reach the app.
func (s *Session) hostLoop(vx *vaxis.Vaxis, ctrl <-chan wire.Msg) {
	defer close(s.finished)
	defer close(s.events)
	focused := false
	for {
		select {
		case <-s.stop:
			return
		case ev := <-vx.Events():
			switch ev := ev.(type) {
			case vaxis.Resize:
				vx.Resize(ev) // keep vaxis size/buffers in sync before the app redraws
				s.setSize(ev.Cols, ev.Rows, ev.XPixel, ev.YPixel)
			case vaxis.Key:
				if ev.EventType == vaxis.EventPress && ev.Keycode == vaxis.KeyEsc {
					return
				}
			case vaxis.FocusIn:
				focused = true
				s.Send(wire.Msg{Type: wire.MsgFocusGained})
				continue
			case vaxis.FocusOut:
				// Only report after a real focus: compositors can emit a
				// spurious FocusOut at map time, which would otherwise
				// close the menu as it opens.
				if focused {
					s.Send(wire.Msg{Type: wire.MsgFocusLost})
				}
				continue
			case vaxis.QuitEvent:
				// The terminal is gone (a signal reached vaxis, which closes
				// itself rather than exiting). Nothing can be drawn again.
				s.quit.Store(true)
				return
			}
			select {
			case s.events <- ev:
			case <-s.stop:
				return
			}
		case m, ok := <-ctrl:
			if !ok {
				// Wire gone: the bar died or tore the stream down.
				s.quit.Store(true)
				return
			}
			if m.Type == wire.MsgClose {
				return
			}
			if m.Geo != nil {
				oldGeo := s.Geometry()
				s.setGeometry(*m.Geo)
				if m.Type == wire.MsgUpdate && s.revealed.Load() &&
					(m.Geo.PanelX != oldGeo.PanelX || m.Geo.PanelY != oldGeo.PanelY) {
					s.k.Move(m.Geo.PanelX, m.Geo.PanelY)
				}
			}
			if m.Theme != nil && m.Type == wire.MsgUpdate {
				s.setTheme(*m.Theme)
				applyMenuSurface(s.k, *m.Theme)
			}
			if m.Type == wire.MsgPlace {
				// What this panel hangs off moved or changed width, so the
				// bar re-ran the placement for us. Lifecycle, not content:
				// the menu app never sees it. A panel still off-screen needs
				// no move — its reveal reads the geometry just stored.
				if m.Geo != nil && s.revealed.Load() {
					s.k.Move(m.Geo.PanelX, m.Geo.PanelY)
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
func awaitResize(vx *vaxis.Vaxis, cols, rows int, timeout time.Duration) (vaxis.Resize, bool) {
	deadline := time.After(timeout)
	for {
		select {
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

// waitOpen blocks until the bar sends MsgOpen, draining vaxis events in the
// meantime so an idle spare never stalls vaxis. Returns false if the wire
// closes, MsgClose arrives, or the terminal quits.
func waitOpen(vx *vaxis.Vaxis, ctrl <-chan wire.Msg) (wire.Msg, bool) {
	for {
		select {
		case ev := <-vx.Events():
			// A signal does not exit this process: vaxis catches it and
			// posts this instead. Discarding it here is what left a culled
			// spare alive until the pool escalated to a kill.
			if _, ok := ev.(vaxis.QuitEvent); ok {
				return wire.Msg{}, false
			}
			// anything else is noise while idle/off-screen
		case m, ok := <-ctrl:
			if !ok || m.Type == wire.MsgClose {
				return wire.Msg{}, false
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
	c := vx.QueryForeground()
	rgb := c.Params()
	return color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}
}

func applyMenuSurface(k *katnip.Kitty, t wire.MenuTheme) {
	if t.HasOpacity {
		_ = k.SetOpacity(t.Opacity)
	} else {
		_ = k.SetOpacity(1.0)
	}
	cols := map[string]any{}
	if t.HasBg {
		cols["background"] = t.Bg
	}
	if t.HasFg {
		cols["foreground"] = t.Fg
	}
	if len(cols) > 0 {
		_ = k.SetColors(cols)
	}
}
