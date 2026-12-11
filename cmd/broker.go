// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/lease"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/rs/zerolog"
)

const revealSafetyTimeout = 5 * time.Second

type outputReveal struct {
	fullscreen   bool
	pointerOnBar bool
	revealed     bool
	origin       float64
	hasOrigin    bool
	hidingUntil  time.Time
	dwellTimer   *time.Timer
	hideTimer    *time.Timer
	dwellGen     uint64
	hideGen      uint64
}

func (st *outputReveal) stopDwell() {
	st.dwellGen++
	if st.dwellTimer != nil {
		st.dwellTimer.Stop()
		st.dwellTimer = nil
	}
}

func (st *outputReveal) stopHide() {
	st.hideGen++
	if st.hideTimer != nil {
		st.hideTimer.Stop()
		st.hideTimer = nil
	}
}

// panelBroker serves the menu panels for every bar. Bars do not pool panels
// themselves: a panel is pinned to one output for its whole life, so the pool
// has to be spread across the monitors by intent, which only something that
// sees every bar can do.
type panelBroker struct {
	log      zerolog.Logger
	listener net.Listener
	broker   *menus.Broker
	catchers *menus.Catchers

	// test seams; default to catchers.SetMode and revealSafetyTimeout
	setCatcherMode func(output string, mode menus.CatcherMode)
	safetyTimeout  time.Duration

	mu         sync.Mutex
	closed     bool
	bars       map[*barConn]struct{}
	outputs    []string
	revealCfg  config.FullscreenRevealSettings
	wmAware    bool
	reveal     map[string]*outputReveal
	shadersDir string
}

// barConn is one bar's connection. the session goroutine is not its only
// writer: a dismissal can come from any bar or from a catcher.
type barConn struct {
	mu     sync.Mutex
	enc    *cbor.Encoder
	output string
	// menu says the bar has a menu up that outside clicks close. guarded by
	// panelBroker.mu
	menu   bool
	fsSent bool
}

func (c *barConn) send(m lease.Msg) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enc.Encode(m)
}

// startBroker begins serving panels. A supervisor that cannot listen keeps
// running: bars fall back to spawning their own panels, which is slower but
// not broken.
//
// shared says panels live in one kitty instance, which the first bar has yet
// to start. The pool waits for it rather than spawning a process per spare,
// which is the thing the instance exists to avoid.
func startBroker(log zerolog.Logger, shared bool, kittyCmd string, pool menus.PoolSettings) *panelBroker {
	l, err := lease.Listen()
	if err != nil {
		log.Warn().Msgf("menus: cannot serve menu panels (%v); each bar will spawn its own", err)
		return nil
	}
	b := &panelBroker{
		log:           log,
		listener:      l,
		broker:        menus.NewBroker(pool),
		bars:          make(map[*barConn]struct{}),
		reveal:        make(map[string]*outputReveal),
		safetyTimeout: revealSafetyTimeout,
	}
	b.catchers = menus.NewCatchers(b.caught)
	b.catchers.SetStripHandler(b.stripHover)
	b.setCatcherMode = b.catchers.SetMode
	logging.Go("supervisor.broker", b.serve)
	if shared {
		b.broker.Rehost(nil)
		b.catchers.Rehost(nil)
	} else if kittyCmd != "" {
		b.broker.Rehost(menus.StandaloneSpawner(kittyCmd))
		b.catchers.Rehost(menus.StandaloneCatcherSpawner(kittyCmd))
	}
	return b
}

// rehost points the pool and the catchers at a new shared instance, or at
// none: nil suspends them until there is an instance to put a panel in again.
// persist says the instance's pipeline uses kitty's persist texture, which
// catchers that covered their output keep at that size until recycled.
func (b *panelBroker) rehost(host *katnip.Host, persist bool, extraEnv ...string) {
	if b == nil {
		return
	}
	if host == nil {
		b.catchers.SetRecycle(0)
		b.broker.Rehost(nil)
		b.catchers.Rehost(nil)
		return
	}
	var recycle time.Duration
	if persist {
		recycle = menus.RecycleAfter
	}
	b.catchers.SetRecycle(recycle)
	b.broker.Rehost(menus.Spawner(host, extraEnv...))
	b.catchers.Rehost(menus.CatcherSpawner(host))
}

func (b *panelBroker) setBarEdge(edge string) {
	if b == nil {
		return
	}
	b.catchers.SetEdge(edge)
}

// setShadersDir remembers the active async shader pipeline dir and broadcasts
// it to every connected bar so it activates effects in place.
func (b *panelBroker) setShadersDir(dir string) {
	if b == nil || dir == "" {
		return
	}
	b.mu.Lock()
	b.shadersDir = dir
	to := make([]*barConn, 0, len(b.bars))
	for bar := range b.bars {
		to = append(to, bar)
	}
	b.mu.Unlock()
	msg := lease.Msg{Type: lease.MsgShaders, Path: dir}
	for _, bar := range to {
		if err := bar.send(msg); err != nil {
			b.log.Debug().Msgf("shaders: notifying %s: %v", label(bar.output), err)
		}
	}
}

// setMenu records whether c has a menu up, and keeps the catchers on screen
// exactly while any bar does.
func (b *panelBroker) setMenu(c *barConn, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	was := c.menu
	c.menu = on
	b.recomputeCatchersLocked()
	if was && !on && c.output != "" {
		if st := b.reveal[c.output]; st != nil && st.revealed && !st.pointerOnBar && !b.hasMenuOnLocked(c.output) {
			b.armHideLocked(c.output, st, b.revealCfg.HideDelay)
		}
	}
}

// dismiss closes the menus on every bar but from, which closed its own.
func (b *panelBroker) dismiss(from *barConn) {
	b.mu.Lock()
	var to []*barConn
	for bar := range b.bars {
		if bar != from && bar.menu {
			to = append(to, bar)
		}
	}
	b.mu.Unlock()
	for _, bar := range to {
		if err := bar.send(lease.Msg{Type: lease.MsgDismiss}); err != nil {
			b.log.Debug().Msgf("menus: dismissing on %s: %v", label(bar.output), err)
		}
	}
}

// caught is a click on a catcher. the catchers go now rather than when the
// bars report back, so a slow bar cannot leave the screen eating clicks.
func (b *panelBroker) caught() {
	b.mu.Lock()
	var to []*barConn
	for bar := range b.bars {
		if bar.menu {
			bar.menu = false
			to = append(to, bar)
		}
	}
	b.recomputeCatchersLocked()
	for out, st := range b.reveal {
		if st.revealed && !st.pointerOnBar && !b.hasMenuOnLocked(out) {
			b.armHideLocked(out, st, b.revealCfg.HideDelay)
		}
	}
	b.mu.Unlock()
	for _, bar := range to {
		if err := bar.send(lease.Msg{Type: lease.MsgDismiss}); err != nil {
			b.log.Debug().Msgf("menus: dismissing on %s: %v", label(bar.output), err)
		}
	}
}

func (b *panelBroker) revealStateLocked(output string) *outputReveal {
	if b.reveal == nil {
		b.reveal = make(map[string]*outputReveal)
	}
	st := b.reveal[output]
	if st == nil {
		st = &outputReveal{}
		b.reveal[output] = st
	}
	return st
}

func (b *panelBroker) anyMenuLocked() bool {
	for bar := range b.bars {
		if bar.menu {
			return true
		}
	}
	return false
}

func (b *panelBroker) hasMenuOnLocked(output string) bool {
	for bar := range b.bars {
		if bar.output == output && bar.menu {
			return true
		}
	}
	return false
}

func (b *panelBroker) hasBarOnLocked(output string) bool {
	for bar := range b.bars {
		if bar.output == output {
			return true
		}
	}
	return false
}

func (b *panelBroker) barsForOutputLocked(output string) []*barConn {
	var out []*barConn
	for bar := range b.bars {
		if bar.output == output {
			out = append(out, bar)
		}
	}
	return out
}

func (b *panelBroker) sendReveal(targets []*barConn, on bool, origin float64, snap bool) {
	msg := lease.Msg{Type: lease.MsgReveal, On: on, Origin: origin, Snap: snap}
	for _, bar := range targets {
		if err := bar.send(msg); err != nil {
			b.log.Debug().Msgf("fullscreen: reveal=%v: %v", on, err)
		}
	}
}

func (b *panelBroker) sendFullscreen(targets []*barConn, on bool) {
	msg := lease.Msg{Type: lease.MsgFullscreen, On: on}
	for _, bar := range targets {
		if err := bar.send(msg); err != nil {
			b.log.Debug().Msgf("fullscreen: state=%v: %v", on, err)
		}
	}
}

func (b *panelBroker) syncFullscreenLocked() (fsOn, fsOff []*barConn) {
	for bar := range b.bars {
		if bar.output == "" {
			continue
		}
		st := b.reveal[bar.output]
		want := b.revealCfg.Enabled && b.wmAware && st != nil && st.fullscreen
		if want == bar.fsSent {
			continue
		}
		bar.fsSent = want
		if want {
			fsOn = append(fsOn, bar)
		} else {
			fsOff = append(fsOff, bar)
		}
	}
	return fsOn, fsOff
}

func (b *panelBroker) desiredModeLocked(output string, anyMenu bool) menus.CatcherMode {
	st := b.reveal[output]
	if anyMenu {
		if st != nil && (st.fullscreen || st.revealed) {
			return menus.CatcherCoverOverlay
		}
		return menus.CatcherCoverTop
	}
	if st != nil && st.revealed {
		return menus.CatcherParkedOverlay
	}
	if b.revealCfg.Enabled {
		if b.wmAware {
			if st != nil && st.fullscreen {
				return menus.CatcherStrip
			}
			return menus.CatcherParked
		}
		if st == nil || !st.pointerOnBar {
			return menus.CatcherStrip
		}
		return menus.CatcherParked
	}
	return menus.CatcherParked
}

func (b *panelBroker) recomputeCatchersLocked() {
	if b.setCatcherMode == nil {
		return
	}
	anyMenu := b.anyMenuLocked()
	seen := make(map[string]struct{}, len(b.outputs)+len(b.reveal))
	for _, out := range b.outputs {
		if out == "" {
			continue
		}
		seen[out] = struct{}{}
		b.setCatcherMode(out, b.desiredModeLocked(out, anyMenu))
	}
	for out := range b.reveal {
		if out == "" {
			continue
		}
		if _, ok := seen[out]; ok {
			continue
		}
		seen[out] = struct{}{}
		b.setCatcherMode(out, b.desiredModeLocked(out, anyMenu))
	}
	for bar := range b.bars {
		out := bar.output
		if out == "" {
			continue
		}
		if _, ok := seen[out]; ok {
			continue
		}
		seen[out] = struct{}{}
		b.setCatcherMode(out, b.desiredModeLocked(out, anyMenu))
	}
}

func (b *panelBroker) setFullscreenReveal(cfg config.FullscreenRevealSettings, wmAware bool) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.revealCfg = cfg
	b.wmAware = wmAware
	var demote []*barConn
	if !cfg.Enabled {
		for out, st := range b.reveal {
			st.stopDwell()
			st.stopHide()
			st.hidingUntil = time.Time{}
			if st.revealed {
				st.revealed = false
				demote = append(demote, b.barsForOutputLocked(out)...)
			}
		}
	}
	b.recomputeCatchersLocked()
	fsOn, fsOff := b.syncFullscreenLocked()
	b.mu.Unlock()
	b.sendFullscreen(fsOn, true)
	b.sendFullscreen(fsOff, false)
	b.sendReveal(demote, false, 0.5, true)
}

func (b *panelBroker) setFullscreenOutputs(fs map[string]bool) {
	if b == nil {
		return
	}
	b.mu.Lock()
	var demote []*barConn
	// clear outputs not present in the snapshot
	for out, st := range b.reveal {
		if !fs[out] && st.fullscreen {
			st.fullscreen = false
			st.stopDwell()
			st.stopHide()
			st.hidingUntil = time.Time{}
			if st.revealed {
				st.revealed = false
				demote = append(demote, b.barsForOutputLocked(out)...)
			}
		}
	}
	for out, on := range fs {
		if out == "" {
			continue
		}
		st := b.revealStateLocked(out)
		was := st.fullscreen
		st.fullscreen = on
		if was && !on {
			st.stopDwell()
			st.stopHide()
			st.hidingUntil = time.Time{}
			if st.revealed {
				st.revealed = false
				demote = append(demote, b.barsForOutputLocked(out)...)
			}
		}
	}
	b.recomputeCatchersLocked()
	fsOn, fsOff := b.syncFullscreenLocked()
	b.mu.Unlock()
	b.sendFullscreen(fsOn, true)
	b.sendFullscreen(fsOff, false)
	b.sendReveal(demote, false, 0.5, true)
}

func (b *panelBroker) stripHover(output string, on bool, origin float64) {
	if b == nil || output == "" {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	st := b.revealStateLocked(output)
	if !on {
		st.stopDwell()
		b.mu.Unlock()
		return
	}
	st.origin = min(max(origin, 0), 1)
	st.hasOrigin = true
	if !b.revealCfg.Enabled || st.revealed || b.anyMenuLocked() {
		b.mu.Unlock()
		return
	}
	if b.wmAware && !st.fullscreen {
		b.mu.Unlock()
		return
	}
	if !b.wmAware && st.pointerOnBar {
		b.mu.Unlock()
		return
	}
	if b.revealCfg.Delay <= 0 {
		targets, orig := b.revealNowLocked(output, st)
		b.mu.Unlock()
		b.sendReveal(targets, true, orig, false)
		return
	}
	st.stopDwell()
	gen := st.dwellGen
	delay := b.revealCfg.Delay
	st.dwellTimer = time.AfterFunc(delay, func() {
		b.dwellFired(output, gen)
	})
	b.mu.Unlock()
}

func (b *panelBroker) dwellFired(output string, gen uint64) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	st := b.reveal[output]
	if st == nil || st.dwellGen != gen {
		b.mu.Unlock()
		return
	}
	st.dwellTimer = nil
	if !b.revealCfg.Enabled || st.revealed || b.anyMenuLocked() {
		b.mu.Unlock()
		return
	}
	if b.wmAware && !st.fullscreen {
		b.mu.Unlock()
		return
	}
	if !b.wmAware && st.pointerOnBar {
		b.mu.Unlock()
		return
	}
	targets, orig := b.revealNowLocked(output, st)
	b.mu.Unlock()
	b.sendReveal(targets, true, orig, false)
}

func (b *panelBroker) revealNowLocked(output string, st *outputReveal) ([]*barConn, float64) {
	st.stopDwell()
	st.stopHide()
	st.hidingUntil = time.Time{}
	st.revealed = true
	b.recomputeCatchersLocked()
	if !st.pointerOnBar && !b.hasMenuOnLocked(output) {
		timeout := b.safetyTimeout
		if timeout <= 0 {
			timeout = revealSafetyTimeout
		}
		b.armHideLocked(output, st, timeout)
	}
	orig := 0.5
	if st.hasOrigin {
		orig = st.origin
	}
	return b.barsForOutputLocked(output), orig
}

func (b *panelBroker) armHideLocked(output string, st *outputReveal, d time.Duration) {
	st.stopHide()
	gen := st.hideGen
	st.hideTimer = time.AfterFunc(d, func() {
		b.hideFired(output, gen)
	})
}

func (b *panelBroker) hideFired(output string, gen uint64) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	st := b.reveal[output]
	if st == nil || st.hideGen != gen {
		b.mu.Unlock()
		return
	}
	st.hideTimer = nil
	if !st.revealed || st.pointerOnBar || b.hasMenuOnLocked(output) {
		b.mu.Unlock()
		return
	}
	st.revealed = false
	if b.revealCfg.Duration > 0 && b.revealCfg.Effect.Name != "" {
		st.hidingUntil = time.Now().Add(b.revealCfg.Duration + 100*time.Millisecond)
	}
	b.recomputeCatchersLocked()
	targets := b.barsForOutputLocked(output)
	orig := 0.5
	if st.hasOrigin {
		orig = st.origin
	}
	b.mu.Unlock()
	b.sendReveal(targets, false, orig, false)
}

func (b *panelBroker) pointerChanged(output string, on bool) {
	if output == "" {
		return
	}
	b.mu.Lock()
	st := b.revealStateLocked(output)
	st.pointerOnBar = on
	var (
		promote []*barConn
		demote  []*barConn
		orig    = 0.5
	)
	if st.hasOrigin {
		orig = st.origin
	}
	if on {
		st.stopDwell()
		st.stopHide()
		if !st.revealed && b.revealCfg.Enabled && time.Now().Before(st.hidingUntil) {
			st.hidingUntil = time.Time{}
			st.revealed = true
			promote = b.barsForOutputLocked(output)
		}
	} else if st.revealed && !b.hasMenuOnLocked(output) {
		if b.revealCfg.HideDelay <= 0 {
			st.stopHide()
			st.revealed = false
			if b.revealCfg.Duration > 0 && b.revealCfg.Effect.Name != "" {
				st.hidingUntil = time.Now().Add(b.revealCfg.Duration + 100*time.Millisecond)
			}
			demote = b.barsForOutputLocked(output)
		} else {
			b.armHideLocked(output, st, b.revealCfg.HideDelay)
		}
	}
	if !b.wmAware || len(demote) > 0 || len(promote) > 0 {
		b.recomputeCatchersLocked()
	}
	b.mu.Unlock()
	b.sendReveal(promote, true, orig, false)
	b.sendReveal(demote, false, orig, false)
}

func (b *panelBroker) serve() {
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return // the listener was closed
		}
		go b.session(conn)
	}
}

// session serves one bar until its connection drops, which is also how a
// dead bar's panels are reclaimed.
func (b *panelBroker) session(conn net.Conn) {
	var held []uint64
	bar := &barConn{enc: cbor.NewEncoder(conn)}
	b.mu.Lock()
	b.bars[bar] = struct{}{}
	b.mu.Unlock()
	defer func() {
		conn.Close()
		b.mu.Lock()
		bar.menu = false
		out := bar.output
		delete(b.bars, bar)
		if out != "" && !b.hasBarOnLocked(out) {
			if st := b.reveal[out]; st != nil {
				st.pointerOnBar = false
				st.revealed = false
				st.stopDwell()
				st.stopHide()
			}
		}
		b.recomputeCatchersLocked()
		b.mu.Unlock()
		if len(held) > 0 {
			b.log.Debug().Msgf("menus: %s went away holding %d panel(s), reclaiming", label(out), len(held))
			b.broker.ReleaseAll(held)
		}
	}()

	dec := cbor.NewDecoder(conn)
	for {
		var m lease.Msg
		if err := dec.Decode(&m); err != nil {
			if !errors.Is(err, io.EOF) {
				b.log.Debug().Msgf("menus: %s connection: %v", label(bar.output), err)
			}
			return
		}

		switch m.Type {
		case lease.MsgHello:
			b.mu.Lock()
			bar.output = m.Output
			sDir := b.shadersDir
			b.recomputeCatchersLocked()
			fsOn, fsOff := b.syncFullscreenLocked()
			b.mu.Unlock()
			b.sendFullscreen(fsOn, true)
			b.sendFullscreen(fsOff, false)
			if sDir != "" {
				if err := bar.send(lease.Msg{Type: lease.MsgShaders, Path: sDir}); err != nil {
					b.log.Debug().Msgf("shaders: notifying %s: %v", label(bar.output), err)
				}
			}

		case lease.MsgPointer:
			b.log.Debug().Msgf("menus: pointer %s %s", map[bool]string{true: "entered", false: "left"}[m.On], label(bar.output))
			b.pointerChanged(bar.output, m.On)
			if m.On {
				b.broker.WarmFor(bar.output)
			}

		case lease.MsgMenu:
			b.setMenu(bar, m.On)

		case lease.MsgDismiss:
			b.dismiss(bar)

		case lease.MsgAcquire:
			id, path, err := b.broker.Acquire(bar.output)
			if err != nil {
				b.log.Warn().Msgf("menus: no panel for %s: %v", label(bar.output), err)
				bar.send(lease.Msg{Type: lease.MsgDenied, Err: err.Error()})
				continue
			}
			if err := bar.send(lease.Msg{Type: lease.MsgGranted, ID: id, Path: path}); err != nil {
				b.broker.Release(id, false)
				return
			}
			held = append(held, id)

		case lease.MsgRelease:
			b.broker.Release(m.ID, m.Warm)
			held = remove(held, m.ID)
		}
	}
}

// setOutputs tells the pool which monitors have a bar, which is what it
// spreads the spares over. Spares anywhere else are reclaimed: the monitor is
// gone, or nobody can click the bar that would open them.
func (b *panelBroker) setOutputs(names []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	prev := b.outputs
	b.outputs = slices.Clone(names)
	for _, out := range prev {
		if out != "" && !slices.Contains(names, out) {
			if st := b.reveal[out]; st != nil && !b.hasBarOnLocked(out) {
				st.stopDwell()
				st.stopHide()
				delete(b.reveal, out)
			}
			if b.setCatcherMode != nil {
				b.setCatcherMode(out, menus.CatcherParked)
			}
		}
	}
	b.recomputeCatchersLocked()
	b.mu.Unlock()
	b.broker.SetOutputs(names)
	b.catchers.SetOutputs(names)
}

func (b *panelBroker) stop() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	for _, st := range b.reveal {
		st.stopDwell()
		st.stopHide()
	}
	b.mu.Unlock()
	b.listener.Close()
	b.catchers.Close()
	b.broker.Close()
}

func remove(ids []uint64, id uint64) []uint64 {
	for i, held := range ids {
		if held == id {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}
