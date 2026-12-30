// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package app

import (
	"slices"
	"sync"
	"time"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/bar"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/modules/tray/sni"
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

// desk is what every bar shares: the menu panel pool, the catchers, and the
// fullscreen reveal state. A panel is pinned to one output for its whole
// life, so the pool has to be spread across the monitors by intent, which
// only something that sees every bar can do.
type desk struct {
	log      zerolog.Logger
	pool     *menus.Pool
	catchers *menus.Catchers
	backoff  *menus.Backoff
	// menusOff is set once at start: no menus and no catchers, only tooltips
	// still get panels
	menusOff bool

	// test seams; default to catchers.SetMode and revealSafetyTimeout
	setCatcherMode func(output string, mode menus.CatcherMode)
	safetyTimeout  time.Duration

	mu         sync.Mutex
	closed     bool
	bars       map[*deskBar]struct{}
	outputs    []string
	revealCfg  config.FullscreenReveal
	wmAware    bool
	reveal     map[string]*outputReveal
	shadersDir string
}

// deskBar is one bar's seat at the desk, its [bar.Seat].
type deskBar struct {
	d      *desk
	output string
	// menu says the bar has a menu up, catch that a click outside it has to
	// be caught. guarded by desk.mu
	menu, catch bool
	fsSent      bool
	hooks       bar.Hooks
}

func (c *deskBar) Acquire() (*menus.Conn, error) {
	conn, err := c.d.pool.Acquire(c.output)
	if err != nil {
		c.d.log.Warn().Msgf("menus: no panel for %s: %v", label(c.output), err)
	}
	return conn, err
}

func (c *deskBar) Pointer(on bool) {
	c.d.log.Debug().Msgf("menus: pointer %s %s", map[bool]string{true: "entered", false: "left"}[on], label(c.output))
	c.d.pointerChanged(c.output, on)
	if on {
		sni.PointerNear()
		c.d.pool.WarmFor(c.output)
	}
}

func (c *deskBar) Menu(on, catch bool) { c.d.setMenu(c, on, catch) }
func (c *deskBar) Dismiss()            { c.d.dismiss(c) }
func (c *deskBar) Leave()              { c.d.leave(c) }

// MenusOff is part of [bar.Desk].
func (b *desk) MenusOff() bool { return b.menusOff }

// newDesk puts the pool and the catchers in host. persist says the shader
// pipeline uses kitty's persist texture, which catchers that covered their
// output keep at that size until recycled.
func newDesk(log zerolog.Logger, host *katnip.Host, pool menus.PoolSettings, menusOff bool) *desk {
	b := &desk{
		log:           log,
		menusOff:      menusOff,
		pool:          menus.NewPool(host, pool),
		bars:          make(map[*deskBar]struct{}),
		reveal:        make(map[string]*outputReveal),
		safetyTimeout: revealSafetyTimeout,
	}
	b.catchers = menus.NewCatchers(host, b.caught)
	b.backoff = menus.NewBackoff(respawnBase, respawnMax, maxFails, steadyRun)
	b.pool.SetBackoff(b.backoff)
	b.catchers.SetBackoff(b.backoff)
	b.catchers.SetStripHandler(b.stripHover)
	b.setCatcherMode = b.catchers.SetMode
	return b
}

// setPersist recycles catchers that covered their output when the pipeline
// keeps a persist texture.
func (b *desk) setPersist(persist bool) {
	var recycle time.Duration
	if persist {
		recycle = menus.RecycleAfter
	}
	b.catchers.SetRecycle(recycle)
}

func (b *desk) setBarEdge(edge string) {
	b.catchers.SetEdge(edge)
}

// reloaded re-applies what a kitty config reload resets on the desk's own
// panels.
func (b *desk) reloaded() {
	b.catchers.Reapply()
	b.pool.Repark()
}

// setShadersDir points the menus at a newly loaded shader pipeline and tells
// every bar, so each activates the effects in place.
func (b *desk) setShadersDir(dir string) {
	if dir == "" {
		return
	}
	b.pool.SetShaders(dir)
	b.mu.Lock()
	b.shadersDir = dir
	to := make([]*deskBar, 0, len(b.bars))
	for bar := range b.bars {
		to = append(to, bar)
	}
	b.mu.Unlock()
	for _, bar := range to {
		bar.hooks.Shaders(dir)
	}
}

// Join seats a bar on output.
func (b *desk) Join(output string, h bar.Hooks) bar.Seat {
	c := &deskBar{d: b, output: output, hooks: h}
	b.mu.Lock()
	b.bars[c] = struct{}{}
	sDir := b.shadersDir
	b.recomputeCatchersLocked()
	fsOn, fsOff := b.syncFullscreenLocked()
	b.mu.Unlock()
	b.sendFullscreen(fsOn, true)
	b.sendFullscreen(fsOff, false)
	if sDir != "" {
		c.hooks.Shaders(sDir)
	}
	return c
}

// leave unseats a bar that went away. Its menus closed with it, and gave
// their panels back as they went.
func (b *desk) leave(bar *deskBar) {
	b.mu.Lock()
	defer b.mu.Unlock()
	bar.menu, bar.catch = false, false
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
}

// setMenu records whether c has a menu up, and keeps the catchers on screen
// exactly while any bar has one that needs them.
func (b *desk) setMenu(c *deskBar, on, catch bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	was := c.menu
	c.menu, c.catch = on, catch
	b.recomputeCatchersLocked()
	if was && !on && c.output != "" {
		if st := b.reveal[c.output]; st != nil && st.revealed && !st.pointerOnBar && !b.hasMenuOnLocked(c.output) {
			b.armHideLocked(c.output, st, b.revealCfg.Val.HideDelay.Go())
		}
	}
}

// dismiss closes the menus on every bar but from, which closed its own.
func (b *desk) dismiss(from *deskBar) {
	b.mu.Lock()
	var to []*deskBar
	for bar := range b.bars {
		if bar != from && bar.menu {
			to = append(to, bar)
		}
	}
	b.mu.Unlock()
	for _, bar := range to {
		bar.hooks.Dismiss()
	}
}

// caught is a click on a catcher. the catchers go now rather than when the
// bars report back, so a slow bar cannot leave the screen eating clicks.
func (b *desk) caught() {
	b.mu.Lock()
	var to []*deskBar
	for bar := range b.bars {
		if bar.menu {
			bar.menu, bar.catch = false, false
			to = append(to, bar)
		}
	}
	b.recomputeCatchersLocked()
	for out, st := range b.reveal {
		if st.revealed && !st.pointerOnBar && !b.hasMenuOnLocked(out) {
			b.armHideLocked(out, st, b.revealCfg.Val.HideDelay.Go())
		}
	}
	b.mu.Unlock()
	for _, bar := range to {
		bar.hooks.Dismiss()
	}
}

func (b *desk) revealStateLocked(output string) *outputReveal {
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

func (b *desk) anyMenuLocked() bool {
	for bar := range b.bars {
		if bar.menu {
			return true
		}
	}
	return false
}

func (b *desk) anyCatchLocked() bool {
	for bar := range b.bars {
		if bar.catch {
			return true
		}
	}
	return false
}

func (b *desk) hasMenuOnLocked(output string) bool {
	for bar := range b.bars {
		if bar.output == output && bar.menu {
			return true
		}
	}
	return false
}

func (b *desk) hasBarOnLocked(output string) bool {
	for bar := range b.bars {
		if bar.output == output {
			return true
		}
	}
	return false
}

func (b *desk) barsForOutputLocked(output string) []*deskBar {
	var out []*deskBar
	for bar := range b.bars {
		if bar.output == output {
			out = append(out, bar)
		}
	}
	return out
}

func (b *desk) sendReveal(targets []*deskBar, on bool, origin float64, snap bool) {
	for _, bar := range targets {
		bar.hooks.Reveal(on, origin, snap)
	}
}

func (b *desk) sendFullscreen(targets []*deskBar, on bool) {
	for _, bar := range targets {
		bar.hooks.Fullscreen(on)
	}
}

func (b *desk) syncFullscreenLocked() (fsOn, fsOff []*deskBar) {
	for bar := range b.bars {
		if bar.output == "" {
			continue
		}
		st := b.reveal[bar.output]
		want := b.revealCfg.On && b.wmAware && st != nil && st.fullscreen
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

func (b *desk) desiredModeLocked(output string, catch bool) menus.CatcherMode {
	st := b.reveal[output]
	if catch {
		if st != nil && (st.fullscreen || st.revealed) {
			return menus.CatcherCoverOverlay
		}
		return menus.CatcherCoverTop
	}
	if st != nil && st.revealed {
		return menus.CatcherParkedOverlay
	}
	if b.revealCfg.On {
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

func (b *desk) recomputeCatchersLocked() {
	if b.setCatcherMode == nil {
		return
	}
	catch := b.anyCatchLocked()
	seen := make(map[string]struct{}, len(b.outputs)+len(b.reveal))
	for _, out := range b.outputs {
		if out == "" {
			continue
		}
		seen[out] = struct{}{}
		b.setCatcherMode(out, b.desiredModeLocked(out, catch))
	}
	for out := range b.reveal {
		if out == "" {
			continue
		}
		if _, ok := seen[out]; ok {
			continue
		}
		seen[out] = struct{}{}
		b.setCatcherMode(out, b.desiredModeLocked(out, catch))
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
		b.setCatcherMode(out, b.desiredModeLocked(out, catch))
	}
}

func (b *desk) setFullscreenReveal(cfg config.FullscreenReveal, wmAware bool) {
	b.mu.Lock()
	b.revealCfg = cfg
	b.wmAware = wmAware
	var demote []*deskBar
	if !cfg.On {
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

func (b *desk) setFullscreenOutputs(fs map[string]bool) {
	b.mu.Lock()
	var demote []*deskBar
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

func (b *desk) stripHover(output string, on bool, origin float64) {
	if output == "" {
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
	if !b.revealCfg.On || st.revealed || b.anyMenuLocked() {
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
	if b.revealCfg.Val.Delay.Go() <= 0 {
		targets, orig := b.revealNowLocked(output, st)
		b.mu.Unlock()
		b.sendReveal(targets, true, orig, false)
		return
	}
	st.stopDwell()
	gen := st.dwellGen
	delay := b.revealCfg.Val.Delay.Go()
	st.dwellTimer = time.AfterFunc(delay, func() {
		b.dwellFired(output, gen)
	})
	b.mu.Unlock()
}

func (b *desk) dwellFired(output string, gen uint64) {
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
	if !b.revealCfg.On || st.revealed || b.anyMenuLocked() {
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

func (b *desk) revealNowLocked(output string, st *outputReveal) ([]*deskBar, float64) {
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

func (b *desk) armHideLocked(output string, st *outputReveal, d time.Duration) {
	st.stopHide()
	gen := st.hideGen
	st.hideTimer = time.AfterFunc(d, func() {
		b.hideFired(output, gen)
	})
}

func (b *desk) hideFired(output string, gen uint64) {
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
	if b.revealCfg.Val.Duration.Go() > 0 && b.revealCfg.Val.Effect.Name != "" {
		st.hidingUntil = time.Now().Add(b.revealCfg.Val.Duration.Go() + 100*time.Millisecond)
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

func (b *desk) pointerChanged(output string, on bool) {
	if output == "" {
		return
	}
	b.mu.Lock()
	st := b.revealStateLocked(output)
	st.pointerOnBar = on
	var (
		promote []*deskBar
		demote  []*deskBar
		orig    = 0.5
	)
	if st.hasOrigin {
		orig = st.origin
	}
	if on {
		st.stopDwell()
		st.stopHide()
		if !st.revealed && b.revealCfg.On && time.Now().Before(st.hidingUntil) {
			st.hidingUntil = time.Time{}
			st.revealed = true
			promote = b.barsForOutputLocked(output)
		}
	} else if st.revealed && !b.hasMenuOnLocked(output) {
		if b.revealCfg.Val.HideDelay.Go() <= 0 {
			st.stopHide()
			st.revealed = false
			if b.revealCfg.Val.Duration.Go() > 0 && b.revealCfg.Val.Effect.Name != "" {
				st.hidingUntil = time.Now().Add(b.revealCfg.Val.Duration.Go() + 100*time.Millisecond)
			}
			demote = b.barsForOutputLocked(output)
		} else {
			b.armHideLocked(output, st, b.revealCfg.Val.HideDelay.Go())
		}
	}
	if !b.wmAware || len(demote) > 0 || len(promote) > 0 {
		b.recomputeCatchersLocked()
	}
	b.mu.Unlock()
	b.sendReveal(promote, true, orig, false)
	b.sendReveal(demote, false, orig, false)
}

// setOutputs tells the pool which monitors have a bar, which is what it
// spreads the spares over. Spares anywhere else are reclaimed: the monitor is
// gone, or nobody can click the bar that would open them.
func (b *desk) setOutputs(names []string) {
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
	b.backoff.Keep(names)
	menus.SetLayout(b.pool, b.catchers)
	b.pool.SetOutputs(names)
	if !b.menusOff {
		b.catchers.SetOutputs(names)
	}
}

func (b *desk) stop() {
	b.mu.Lock()
	b.closed = true
	for _, st := range b.reveal {
		st.stopDwell()
		st.stopHide()
	}
	b.mu.Unlock()
	b.catchers.Close()
	b.pool.Close()
}
