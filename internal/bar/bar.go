// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package bar is one bar: its panel, its menus, and the loop that draws it.
package bar

import (
	"context"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/rs/zerolog"
	"go.rockorager.dev/vaxis"
)

// Tag is the katnip tag of the bar on output.
func Tag(output string) string { return "bar:" + output }

// latest is a one-slot mailbox where a newer value replaces an unread one.
type latest[T any] struct {
	mu sync.Mutex
	c  chan T
}

func newLatest[T any]() *latest[T] { return &latest[T]{c: make(chan T, 1)} }

func (l *latest[T]) put(v T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.c:
	default:
	}
	l.c <- v
}

// Shared is what every bar gets from the app, fixed for the run.
type Shared struct {
	Strict bool
	// Fixture and Control are the preview harness's, empty outside it
	Fixture string
	Control string
}

// Desk is what the bars share, as one bar sees it.
type Desk interface {
	// Join seats a bar on output. The desk may call the hooks from then on,
	// before Join returns too.
	Join(output string, h Hooks) Seat
	// MenusOff says menus cannot work here, only tooltips.
	MenusOff() bool
}

// Seat is one bar's place at the desk.
type Seat interface {
	menus.Link
	Leave()
}

// Hooks is what the desk tells a bar. They must not block.
type Hooks struct {
	Dismiss    func()
	Reveal     func(on bool, origin float64, snap bool)
	Fullscreen func(on bool)
	Shaders    func(dir string)
}

type barReload struct {
	f      *config.File
	issues config.Issues
}

type revealSignal struct {
	on     bool
	origin float64
	snap   bool
}

// Bar is one output's bar: its panel, its menus, and the loop that draws it.
type Bar struct {
	output string
	log    zerolog.Logger
	app    Shared
	p      *katnip.Panel
	mon    *monitor.Tracker
	seat   Seat
	menus  *menus.Menus

	cfg       *config.File
	cfgIssues config.Issues
	shaderDir string

	quit     chan struct{}
	quitOnce sync.Once

	reloads      *latest[barReload]
	kittyReloads *latest[struct{}]
	reveal       *latest[revealSignal]
	fullscreen   *latest[bool]
	shaders      *latest[string]
}

// New seats a bar for output at d. p is its panel, which the bar owns from
// here on.
func New(output string, log zerolog.Logger, app Shared, p *katnip.Panel, d Desk, f *config.File, issues config.Issues) *Bar {
	b := &Bar{
		output:       output,
		log:          log,
		app:          app,
		p:            p,
		mon:          monitor.New(output),
		cfg:          f,
		cfgIssues:    issues,
		quit:         make(chan struct{}),
		reloads:      newLatest[barReload](),
		kittyReloads: newLatest[struct{}](),
		reveal:       newLatest[revealSignal](),
		fullscreen:   newLatest[bool](),
		shaders:      newLatest[string](),
	}
	b.seat = d.Join(output, Hooks{
		// closing menus can wait on their panels
		Dismiss: func() { go b.menus.Dismiss() },
		Reveal: func(on bool, origin float64, snap bool) {
			b.reveal.put(revealSignal{on: on, origin: origin, snap: snap})
		},
		Fullscreen: b.fullscreen.put,
		Shaders:    b.shaders.put,
	})
	b.menus = menus.New(b.seat, b.mon)
	if d.MenusOff() {
		b.menus.Disable()
	}
	return b
}

// Reload hands the bar a newly read config.
func (b *Bar) Reload(f *config.File, issues config.Issues) {
	b.reloads.put(barReload{f: f, issues: issues})
}

// KittyReloaded says kitty reread its config, which resets what the bar set.
func (b *Bar) KittyReloaded() { b.kittyReloads.put(struct{}{}) }

// Stop asks the loop to return; it does not wait.
func (b *Bar) Stop() { b.quitOnce.Do(func() { close(b.quit) }) }

// Close gives back what the bar holds once its loop is over.
func (b *Bar) Close() {
	b.menus.Close()
	b.seat.Leave()
	if err := b.p.Close(); err != nil {
		b.log.Debug().Msgf("closing panel: %v", err)
	}
}

// setLayer moves the bar between layers. kitty takes the request over its
// socket, which can overtake frames still queued on the terminal, so the
// terminal is drained first: a hide must not drop the bar below windows
// before its last frame is up.
func (b *Bar) setLayer(vx *vaxis.Vaxis, layer string) error {
	l := katnip.LayerTop
	switch layer {
	case "overlay":
		l = katnip.LayerOverlay
	case "bottom":
		l = katnip.LayerBottom
	case "background":
		l = katnip.LayerBackground
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	vx.QueryForegroundContext(ctx)
	cancel()
	return b.p.Configure(katnip.WithLayer(l))
}

// Options are the panel every bar runs in, pinned to output. The kitty
// tuning is not here: it is instance-wide (see hostOverrides).
func Options(output string, bar config.BarSettings) []katnip.Option {
	opts := []katnip.Option{
		katnip.WithTag(Tag(output)),
		katnip.WithClass("pawbar", ""),
		katnip.WithFocus(katnip.FocusNotAllowed),
	}
	if output != "" {
		opts = append(opts, katnip.WithOutput(output))
	}
	// the cell size is not known yet: cell margins start at 0 and the bar
	// loop sets them once kitty reports it
	return append(opts, barGeometry(bar, marginPx(bar.Layout.Margin, 0, 0))...)
}

// marginPx is a margin box in logical px, [top, right, bottom, left]. cell
// sides need the cell size, and are 0 without it.
func marginPx(m module.Box, cw, ch float64) [4]int {
	side := func(l module.Length, c float64) int {
		if l.Px {
			return l.Value
		}
		return int(math.Round(float64(l.Value) * c))
	}
	return [4]int{side(m.Top, ch), side(m.Right, cw), side(m.Bottom, ch), side(m.Left, cw)}
}

// barGeometry is the part of the bar's panel a config reload can change.
func barGeometry(bar config.BarSettings, margin [4]int) []katnip.Option {
	h := max(bar.Layout.Height.Value, 1)
	vertical := bar.Layout.Edge == "left" || bar.Layout.Edge == "right"
	opts := []katnip.Option{
		katnip.WithEdge(bar.KatnipEdge()),
		katnip.WithMargins(margin[0], margin[1], margin[2], margin[3]),
	}
	// the other axis is reset to 0 so an edge change does not keep the old size
	switch {
	case vertical && bar.Layout.Height.Px:
		opts = append(opts, katnip.WithLines(0), katnip.WithPixelSize(h, 0))
	case vertical:
		opts = append(opts, katnip.WithLines(0), katnip.WithColumns(h))
	case bar.Layout.Height.Px:
		opts = append(opts, katnip.WithColumns(0), katnip.WithPixelSize(0, h))
	default:
		opts = append(opts, katnip.WithColumns(0), katnip.WithLines(h))
	}
	if bar.Layout.ExclusiveZone.Auto {
		opts = append(opts, katnip.WithAutoExclusiveZone())
	} else {
		opts = append(opts, katnip.WithExclusiveZone(bar.Layout.ExclusiveZone.Value))
	}
	return opts
}

func rgbColor(v uint32) color.Color {
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func applyBarSurface(p *katnip.Panel, bar config.BarSettings, backdrop bool) {
	bgRGB, hasBg, opacity := bar.ResolvedSurface(backdrop, kittyOpacity())
	setBarBg(p, bgRGB, hasBg)
	_ = p.SetOpacity(opacity)
}

// setBarBg goes back to kitty.conf's background when bar.bg is unset, so
// dropping it on reload doesn't leave the old color behind.
func setBarBg(p *katnip.Panel, bgRGB uint32, hasBg bool) {
	var c color.Color
	if hasBg {
		c = rgbColor(bgRGB)
	}
	_ = p.SetColors(map[string]color.Color{"background": c})
}

func syncBarBackdrop(p *katnip.Panel, bar config.BarSettings, painter *effects.Painter, active bool) {
	if active {
		bgRGB, hasBg, _ := bar.ResolvedSurface(true, kittyOpacity())
		setBarBg(p, bgRGB, hasBg)
		_ = p.SetOpacity(0.0)
		alpha, _ := barBgAlpha(bar)
		painter.SetBackdrop(true, alpha)
		return
	}
	painter.SetBackdrop(false, 1.0)
	applyBarSurface(p, bar, false)
}

func applyBarSpacing(p *katnip.Panel, scale float64, bar config.BarSettings, sz vaxis.Resize, lastPad *float64) {
	padPt := 0.0
	if bar.Layout.Height.Px && bar.Layout.Height.Value > 0 && (bar.Layout.Edge == "top" || bar.Layout.Edge == "bottom" || bar.Layout.Edge == "") && sz.Rows > 0 && sz.YPixel > 0 {
		cellHLog := float64(sz.YPixel) / float64(sz.Rows) / scale
		targetRows := max(bar.Layout.Rows, 1)
		if float64(targetRows)*cellHLog > float64(bar.Layout.Height.Value) {
			targetRows = sz.Rows
		}
		padLog := (float64(bar.Layout.Height.Value) - float64(targetRows)*cellHLog) / 2.0
		if padLog > 0.5 {
			// kitty set-spacing takes points (96 dpi -> 0.75 pt per logical px)
			padPt = padLog * 0.75
		}
	}
	if math.Abs(padPt-*lastPad) <= 0.1 {
		return
	}
	*lastPad = padPt
	_ = p.SetSpacing(katnip.PadTop(padPt), katnip.PadBottom(padPt))
}

func applyBarPanelGeometry(p *katnip.Panel, prev, next config.BarSettings, margin [4]int) {
	if prev.Layout.Edge == next.Layout.Edge && prev.Layout.Margin == next.Layout.Margin &&
		prev.Layout.Height.Equal(next.Layout.Height) && prev.Layout.ExclusiveZone.Equal(next.Layout.ExclusiveZone) &&
		prev.Layout.Rows == next.Layout.Rows {
		return
	}
	_ = p.Configure(barGeometry(next, margin)...)
}

func barBgAlpha(bar config.BarSettings) (alpha float64, wantsBackdrop bool) {
	alpha = kittyOpacity()
	if bar.Opacity != nil {
		alpha = *bar.Opacity
	}
	if bar.Bg == "" {
		return alpha, false
	}
	sc, err := config.ParseSurfaceColor(bar.Bg)
	if err != nil {
		return alpha, false
	}
	if sc.Transparent {
		return 0.0, true
	}
	if sc.HasAlpha && sc.Alpha < 1.0 {
		return alpha * sc.Alpha, true
	}
	return alpha, false
}

func barThicknessPx(b config.BarSettings) int {
	if b.Layout.Height.Px && b.Layout.Height.Value > 0 {
		return b.Layout.Height.Value
	}
	return 0
}

// KittyFontFamily is the font kitty's grid gets; empty for a proportional one,
// so kitty keeps a monospace grid.
func KittyFontFamily(f module.FontSpec) string {
	if f.Proportional {
		return ""
	}
	return f.Family
}

// setTextCell hands the shaper the panel's cell in pixels. Everything it
// draws is measured off the cell, so this is what keeps a rasterised run the
// same size as the text beside it.
func setTextCell(sh *text.Shaper, size vaxis.Resize) {
	if size.Cols <= 0 || size.Rows <= 0 {
		return
	}
	sh.SetCellSize(size.XPixel/size.Cols, size.YPixel/size.Rows)
}
