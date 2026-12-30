// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"slices"
	"sync"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/logging"
)

// PanelOverrides is the one copy of the kitty tuning every menu panel
// (and historically each menu package) needs: pinned font size so cell
// metrics match the bar, no zoom/cursor noise, no dangerous paste.
//
// Panels in one instance cannot carry their own -o, so these go on the
// instance.
// PanelFontSize is the size pinned below, in points. The text shaper needs
// it to ask kitty for the metrics the panel is actually drawing at.
const PanelFontSize = 12

var PanelOverrides = []string{
	"font_size=12",
	// kitty otherwise creates panels at 400px before resizing to 1 line,
	// making compositors briefly reserve a 400px exclusive zone on startup
	"remember_window_size=no",
	"initial_window_height=1c",
	"cursor_trail=0",
	"cursor_shape=beam",
	"cursor=#000000",
	"paste_actions=replace-dangerous-control-codes",
	"map kitty_mod+equal       no_op",
	"map kitty_mod+plus        no_op",
	"map kitty_mod+kp_add      no_op",
	"map cmd+plus              no_op",
	"map cmd+equal             no_op",
	"map shift+cmd+equal       no_op",
	"map kitty_mod+minus       no_op",
	"map kitty_mod+kp_subtract no_op",
	"map cmd+minus             no_op",
	"map shift+cmd+minus       no_op",
	"map kitty_mod+backspace   no_op",
	"map cmd+0                 no_op",
	"draw_minimal_borders=yes",
	// Pin padding to zero so a panel's on-screen footprint is exactly
	// its cells and menus can sit flush with the screen edge.
	"window_padding_width=0",
	// center offsets the cell grid by 1px on HiDPI panels, making kitty drop
	// pointer events at y=0
	"placement_strategy=top",

	// kitty costs more idle CPU than pawbar does. Everything below turns
	// off work a bar panel can never use. The user's own overrides are
	// appended after these, and kitty takes the last -o, so anything here
	// stays overridable.

	// a one row panel was keeping 2000 rows of scrollback.
	"scrollback_lines=0",
	// pattern-scans the cells under a pointer that lives on this bar.
	"detect_urls=no",
	// pawbar emits no OSC 8.
	"allow_hyperlinks=no",
	// 33 default mappings on a surface pawbar owns every click of.
	"clear_all_mouse_actions=yes",
	// also stops the pointer vanishing mid-hover.
	"mouse_hide_wait=0",
	// there is no shell in this process.
	"shell_integration=disabled",
	"disable_ligatures=always",
	"wayland_enable_ime=no",
	"enable_audio_bell=no",
	"cursor_blink_interval=0",
	"default_pointer_shape=arrow",
}

const (
	// warmCols/warmRows are the spare's placeholder size. The host waits
	// for the panel to settle at exactly this size before announcing
	// readiness: a freshly mapped panel first reports a wrong-scale
	// transient, then settles to its configured size at the output's real
	// scale — rendering before that would lay out at the wrong metrics.
	warmCols = 20
	warmRows = 5
	// offScreenMargin parks a warm spare this many logical units past the
	// rightmost monitor, where the compositor maps it invisibly. The menu
	// is brought on-screen by a later Move (the reveal).
	offScreenMargin = 2000
)

// Panel tags, which name pawbar's windows in kitty (and to the screenshot
// command), and classes, the layer shell namespaces compositor rules match.
const (
	SpareTag     = "menu"
	SpareClass   = "pawpanel"
	CatcherClass = "pawcatch"
)

// CatcherTag names the catcher on output.
func CatcherTag(output string) string { return "catcher:" + output }

// layout is every connected monitor. wlroots compositors draw a panel that is
// off its own output on whatever output it lands on.
var layout struct {
	mu   sync.Mutex
	mons []outputs.Monitor
}

// setLayout reports whether a parked panel has to move.
func setLayout(mons []outputs.Monitor) bool {
	layout.mu.Lock()
	defer layout.mu.Unlock()
	prev := layout.mons
	layout.mons = slices.Clone(mons)
	return slices.ContainsFunc(mons, func(m outputs.Monitor) bool {
		old, ok := findMonitor(prev, m.Name)
		return ok && pastLayout(old, prev) != pastLayout(m, mons)
	})
}

// pastLayout is past the right edge of every monitor, counted from mon's left
// edge.
func pastLayout(mon outputs.Monitor, mons []outputs.Monitor) int {
	edge := mon.X + mon.ScaledWidth
	for _, m := range mons {
		edge = max(edge, m.X+m.ScaledWidth)
	}
	return edge - mon.X + offScreenMargin
}

// parkX is where a panel waits off-screen, far enough right to be invisible
// when the output is unknown.
func parkX(mon outputs.Monitor) int {
	if mon.ScaledWidth <= 0 {
		return 100000
	}
	layout.mu.Lock()
	defer layout.mu.Unlock()
	if now, ok := findMonitor(layout.mons, mon.Name); ok {
		mon = now
	}
	return pastLayout(mon, layout.mons)
}

// spareOptions describe a warm menu host on mon: pinned to that output (so
// its cell scale matches the eventual on-screen scale even while parked off
// it), parked past every monitor, with a non-grabbing focus policy so an
// idle spare never steals the keyboard. The host maps itself off-screen
// (paying the map round-trip while idle) and switches to exclusive focus only
// when a menu reveals it. The size is a placeholder; the host resizes to the
// real menu on open.
func spareOptions(mon outputs.Monitor) []katnip.Option {
	opts := []katnip.Option{
		katnip.WithTag(SpareTag),
		katnip.WithClass(SpareClass, ""),
		katnip.WithHidden(),
		katnip.WithEdge(katnip.EdgeNone),
		katnip.WithColumns(warmCols),
		katnip.WithLines(warmRows),
		katnip.WithPosition(parkX(mon), 0),
		// parked on top; the reveal promotes to overlay, above the catchers
		katnip.WithLayer(katnip.LayerTop),
		katnip.WithFocus(katnip.FocusNotAllowed),
	}
	if mon.Name != "" {
		opts = append(opts, katnip.WithOutput(mon.Name))
	}
	return opts
}

// startSpare opens a menu host on mon and waits for it to warm up.
func startSpare(host *katnip.Host, mon outputs.Monitor, fxDir string, gen uint64) (*spare, error) {
	p, err := host.Open(spareOptions(mon)...)
	if err != nil {
		return nil, err
	}
	sp := newSpare(mon, gen)
	sp.panel = p
	quit := make(chan struct{})
	go func() {
		select {
		case <-sp.stop:
		case <-p.Done():
		}
		close(quit)
	}()
	logging.Go("menus.host", func() {
		defer close(sp.done)
		defer func() { _ = p.Close() }()
		runHost(p, mon, fxDir, sp.in, sp.out, quit)
	})
	if !sp.awaitReady() {
		sp.kill()
		return nil, errors.New("menus: spare died before ready")
	}
	return sp, nil
}
