// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/lease"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/monitor"
)

// A bar does not pool menu panels. The supervisor does, for the whole
// desktop, and hands one over when this bar is clicked; see [Broker] and
// package lease. This file is the bar's end of that: where a menu panel
// comes from, and how it goes back.

// panelConn is a bar's grip on one menu panel: the wire, and the two halves
// of letting go of it.
type panelConn struct {
	enc *cbor.Encoder
	dec *cbor.Decoder

	// release hands the panel back to its owner. warm says the panel parked
	// itself and can be reused; without it the owner kills it. Safe to call
	// while this process is still reading the wire, which is what makes it
	// the escalation for a panel that never answers MsgClose.
	release func(warm bool)
	// free drops this process's mapping of the wire. Only safe once nothing
	// here reads it any more: the memory goes away under a blocked read.
	free func()
}

// panelSource supplies menu panels to this bar.
type panelSource interface {
	acquire() (*panelConn, error)
	pointer(on bool)
	// menu says whether this bar has a menu outside clicks should close
	menu(on bool)
	// dismiss tells the other bars this one was clicked
	dismiss()
}

var (
	sourceMu     sync.Mutex
	source       panelSource
	onReveal     func(on bool, origin float64, snap bool)
	onFullscreen func(on bool)
	onShaders    func(dir string)
)

// Connect attaches the bar to the supervisor's panel broker. Call it once
// the bar is up: menus then open without paying the kitty spawn cost, and
// the broker learns which monitor this bar is.
func Connect() { panels() }

// SetRevealHandler installs the callback invoked when the supervisor asks
// this bar to promote over a fullscreen window or drop back down.
func SetRevealHandler(fn func(on bool, origin float64, snap bool)) {
	sourceMu.Lock()
	onReveal = fn
	s := source
	sourceMu.Unlock()
	if l, ok := s.(*leased); ok {
		l.client.OnReveal(fn)
	}
}

// SetFullscreenHandler installs the callback invoked when the supervisor
// reports whether this bar's output currently has a fullscreen window.
func SetFullscreenHandler(fn func(on bool)) {
	sourceMu.Lock()
	onFullscreen = fn
	s := source
	sourceMu.Unlock()
	if l, ok := s.(*leased); ok {
		l.client.OnFullscreen(fn)
	}
}

// SetShadersHandler installs the callback invoked when the supervisor loads
// an async-compiled shader pipeline into kitty.
func SetShadersHandler(fn func(dir string)) {
	sourceMu.Lock()
	onShaders = fn
	s := source
	sourceMu.Unlock()
	if l, ok := s.(*leased); ok {
		l.client.OnShaders(fn)
	}
}

// PointerPresent reports the pointer entering or leaving this bar. The
// spares live on the output the pointer is on — there is one cursor, so
// that is the only bar whose menus can be opened next.
func PointerPresent(on bool) { panels().pointer(on) }

func panels() panelSource {
	sourceMu.Lock()
	defer sourceMu.Unlock()
	if source == nil {
		source = dial()
	}
	return source
}

func dial() panelSource {
	// off the lease reader: closing a menu writes to its panel, which can block
	c, err := lease.Dial(monitor.Self(), func() { go dismissLocal() })
	if err != nil {
		logging.Log.Warn().Msgf("menus: no panel broker (%v); spawning menu panels locally", err)
		return local{}
	}
	if onReveal != nil {
		c.OnReveal(onReveal)
	}
	if onFullscreen != nil {
		c.OnFullscreen(onFullscreen)
	}
	if onShaders != nil {
		c.OnShaders(onShaders)
	}
	return &leased{client: c}
}

// leased takes panels from the supervisor.
type leased struct {
	client *lease.Client
	on     atomic.Bool
	// guarded by menuSync
	menuOn bool
}

func (s *leased) acquire() (*panelConn, error) {
	id, path, err := s.client.Acquire()
	if err != nil {
		return nil, err
	}
	// The wire is a katnip stream the supervisor created; taking it over is
	// seamless because its cursors live in the shared memory, and the host
	// says nothing between MsgReady and the MsgOpen below.
	stream, err := katnip.OpenStream(path)
	if err != nil {
		s.client.Release(id, false)
		return nil, fmt.Errorf("menus: attaching the panel wire: %w", err)
	}
	// Unmapping before the release is what makes the hand-back safe: the
	// wire has one read cursor, so the supervisor may only pick it up once
	// this process has provably let go.
	return newConn(stream, func(warm bool) { s.client.Release(id, warm) }, stream.Close), nil
}

func (s *leased) pointer(on bool) {
	if s.on.Swap(on) == on {
		return
	}
	if err := s.client.Pointer(on); err != nil {
		logging.Log.Debug().Msgf("menus: reporting the pointer: %v", err)
	}
}

func (s *leased) menu(on bool) {
	if s.menuOn == on {
		return
	}
	s.menuOn = on
	if err := s.client.Menu(on); err != nil {
		logging.Log.Debug().Msgf("menus: reporting the menu: %v", err)
	}
}

func (s *leased) dismiss() {
	if err := s.client.Dismiss(); err != nil {
		logging.Log.Debug().Msgf("menus: reporting a bar click: %v", err)
	}
}

// local is the fallback for a bar running without a supervisor (started by
// hand, or during development): it spawns its own panel per menu, cold. No
// pooling — one bar on its own has nobody to share spares with, and the
// pre-warming exists to be shared.
type local struct{}

func (local) acquire() (*panelConn, error) {
	mon, _ := monitor.Info()
	sp, err := warmSpare(mon, spawnHostPanel, nil)
	if err != nil {
		return nil, err
	}
	// Nothing to hand a panel back to, so releasing it means killing it;
	// kill reaps the process first and only then unmaps, which is the
	// opposite order to a leased panel and why each source picks its own.
	return newConn(sp.panel.ReadWriter(), func(bool) { sp.kill() }, func() {}), nil
}

func (local) pointer(bool) {}

// a bar on its own has no catcher and no other bars to tell
func (local) menu(bool) {}
func (local) dismiss()  {}

func newConn(rw io.ReadWriter, release func(bool), free func()) *panelConn {
	var freeOnce, releaseOnce sync.Once
	return &panelConn{
		enc: cbor.NewEncoder(rw),
		dec: cbor.NewDecoder(rw),
		// A panel is handed back once: the close timeout and the wire
		// ending both get here, and whichever is first is the truth.
		release: func(warm bool) { releaseOnce.Do(func() { release(warm) }) },
		// Unmapping twice could take out whatever mapping landed at that
		// address in between, so it happens exactly once.
		free: func() { freeOnce.Do(free) },
	}
}
