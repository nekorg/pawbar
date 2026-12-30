// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"go.rockorager.dev/vaxis"
)

// a catcher is an invisible panel over an output, under the menus and clear
// of the bar. layer-shell has no event for a click outside a surface, so
// something has to be there to be clicked.

// catcherOptions park a catcher the way a spare is parked: mapped, off
// every monitor. menus sit on the overlay layer, so a catcher
// never comes up over one whatever order they mapped in.
func catcherOptions(mon outputs.Monitor) []katnip.Option {
	return []katnip.Option{
		katnip.WithTag(CatcherTag(mon.Name)),
		katnip.WithClass(CatcherClass, ""),
		katnip.WithEdge(katnip.EdgeNone),
		katnip.WithColumns(1),
		katnip.WithLines(1),
		katnip.WithPosition(parkX(mon), 0),
		katnip.WithLayer(katnip.LayerTop),
		katnip.WithFocus(katnip.FocusNotAllowed),
		katnip.WithOutput(mon.Name),
	}
}

// RecycleAfter is how long menus stay closed before catchers are recycled,
// see SetRecycle.
const RecycleAfter = 5 * time.Second

// CatcherMode is the role one output's catcher panel is currently in.
type CatcherMode uint8

const (
	CatcherParked        CatcherMode = iota // off-screen on top layer
	CatcherParkedOverlay                    // off-screen on overlay layer
	CatcherStrip                            // 2px invisible hover strip at y=0 on overlay
	CatcherCoverTop                         // full output cover on top layer
	CatcherCoverOverlay                     // full output cover on overlay layer
)

func (m CatcherMode) isCover() bool {
	return m == CatcherCoverTop || m == CatcherCoverOverlay
}

func (m CatcherMode) msgType() wire.MsgType {
	switch m {
	case CatcherParkedOverlay:
		return wire.MsgHideOverlay
	case CatcherStrip:
		return wire.MsgStrip
	case CatcherCoverTop:
		return wire.MsgShow
	case CatcherCoverOverlay:
		return wire.MsgShowOverlay
	default:
		return wire.MsgHide
	}
}

// Catchers keeps one catcher per output with a bar and switches each between
// parked, top-edge hover strip, and full-output cover.
type Catchers struct {
	mu          sync.Mutex
	live        map[string]*catcher
	outputs     []string
	modes       map[string]CatcherMode
	defaultMode CatcherMode
	edge        string
	closed      bool

	// recycling: catchers being replaced, still updated with the rest until
	// their replacement is up
	retiring map[*catcher]bool
	recycle  time.Duration
	// at least one catcher covered its output since the last recycle
	grown bool
	timer *time.Timer

	onClick  func()
	onStrip  func(output string, on bool, origin float64)
	monitors func() ([]outputs.Monitor, error)
	backoff  *Backoff

	// seams for tests: open puts a catcher's panel up, drive runs it until
	// it has to go
	open  func(outputs.Monitor) (*katnip.Panel, error)
	drive func(c *catcher, p *katnip.Panel, h catcherHooks)
}

// catcherHooks are what a running catcher reports to.
type catcherHooks struct {
	click     func()
	strip     func(on bool, origin float64)
	stripEdge func() string
}

// NewCatchers keeps the catchers in host. onClick runs on a catcher's
// goroutine.
func NewCatchers(host *katnip.Host, onClick func()) *Catchers {
	return &Catchers{
		live:     make(map[string]*catcher),
		modes:    make(map[string]CatcherMode),
		retiring: make(map[*catcher]bool),
		onClick:  onClick,
		monitors: outputs.GetMonitors,
		open: func(mon outputs.Monitor) (*katnip.Panel, error) {
			return host.Open(catcherOptions(mon)...)
		},
		drive: runCatcher,
	}
}

// SetBackoff holds catcher starts back on outputs whose panels keep failing.
func (cs *Catchers) SetBackoff(bo *Backoff) {
	cs.mu.Lock()
	cs.backoff = bo
	cs.mu.Unlock()
}

// SetEdge sets the bar edge ("top" or "bottom") where fullscreen reveal hover strips sit.
func (cs *Catchers) SetEdge(edge string) {
	if edge != "bottom" {
		edge = "top"
	}
	cs.mu.Lock()
	cs.edge = edge
	cs.mu.Unlock()
}

func (cs *Catchers) stripEdge() string {
	cs.mu.Lock()
	e := cs.edge
	cs.mu.Unlock()
	if e == "" {
		return "top"
	}
	return e
}

// SetStripHandler installs the callback fired when the pointer enters or
// leaves an output's top-edge strip. Runs on the catcher's reader goroutine.
func (cs *Catchers) SetStripHandler(fn func(output string, on bool, origin float64)) {
	cs.mu.Lock()
	cs.onStrip = fn
	cs.mu.Unlock()
}

// SetOutputs names the outputs with a bar. it is also what brings back a
// catcher that died, see [Backoff.OnRetry].
func (cs *Catchers) SetOutputs(names []string) {
	cs.mu.Lock()
	if cs.closed {
		cs.mu.Unlock()
		return
	}
	cs.outputs = slices.Clone(names)
	var stale []*catcher
	for name, c := range cs.live {
		if !slices.Contains(names, name) {
			stale = append(stale, c)
			delete(cs.live, name)
		}
	}
	for c := range cs.retiring {
		if !slices.Contains(names, c.mon.Name) {
			stale = append(stale, c)
			delete(cs.retiring, c)
		}
	}
	var missing []string
	for _, name := range names {
		// the unpinned fallback bar has no output to cover
		if name != "" && cs.live[name] == nil {
			missing = append(missing, name)
		}
	}
	cs.mu.Unlock()

	for _, c := range stale {
		c.stop()
	}
	if len(missing) == 0 {
		return
	}

	mons, err := cs.monitors()
	if err != nil {
		logging.Log.Debug().Msgf("menus: monitor query for catchers failed: %v", err)
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.closed {
		return
	}
	for _, name := range missing {
		if cs.live[name] != nil {
			continue
		}
		mon, ok := findMonitor(mons, name)
		if !ok || !cs.backoff.allow(name) {
			continue
		}
		cs.start(name, mon)
	}
}

// modeFor returns the desired mode for name. cs.mu is held.
func (cs *Catchers) modeFor(name string) CatcherMode {
	if m, ok := cs.modes[name]; ok {
		return m
	}
	return cs.defaultMode
}

// anyCover reports whether any output currently wants full-output cover. cs.mu is held.
func (cs *Catchers) anyCover() bool {
	if cs.defaultMode.isCover() {
		return true
	}
	for _, m := range cs.modes {
		if m.isCover() {
			return true
		}
	}
	return false
}

// updateRecycle arms or cancels the post-cover recycle timer. cs.mu is held.
func (cs *Catchers) updateRecycle() {
	if cs.anyCover() {
		cs.grown = true
		if cs.timer != nil {
			cs.timer.Stop()
		}
		return
	}
	if cs.grown && cs.recycle > 0 {
		if cs.timer == nil {
			cs.timer = time.AfterFunc(cs.recycle, cs.recycleNow)
		} else {
			cs.timer.Reset(cs.recycle)
		}
	}
}

// start runs a new catcher for the output. cs.mu is held.
func (cs *Catchers) start(name string, mon outputs.Monitor) *catcher {
	c := newCatcher()
	c.mon = mon
	cs.live[name] = c
	c.want(cs.modeFor(name))
	h := catcherHooks{
		click: cs.onClick,
		strip: func(on bool, origin float64) {
			cs.mu.Lock()
			fn := cs.onStrip
			cs.mu.Unlock()
			if fn != nil {
				fn(mon.Name, on, origin)
			}
		},
		stripEdge: cs.stripEdge,
	}
	bo := cs.backoff
	logging.Go("menus.catcher", func() { c.run(cs.open, cs.drive, mon, h, bo, func() { cs.forget(name, c) }) })
	return c
}

// Reapply puts every catcher's see-through surface back, after a kitty
// config reload reset it.
func (cs *Catchers) Reapply() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, c := range cs.live {
		c.reapply()
	}
	for c := range cs.retiring {
		c.reapply()
	}
}

func (cs *Catchers) repark() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	again := func(c *catcher) {
		if m := cs.modeFor(c.mon.Name); m == CatcherParked || m == CatcherParkedOverlay {
			c.want(m)
		}
	}
	for _, c := range cs.live {
		again(c)
	}
	for c := range cs.retiring {
		again(c)
	}
}

// SetMode sets the desired mode for one output's catcher.
func (cs *Catchers) SetMode(output string, mode CatcherMode) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cur, ok := cs.modes[output]; ok && cur == mode {
		return
	} else if !ok && mode == cs.defaultMode {
		return
	}
	cs.modes[output] = mode
	if c := cs.live[output]; c != nil {
		c.want(mode)
	}
	for c := range cs.retiring {
		if c.mon.Name == output {
			c.want(mode)
		}
	}
	cs.updateRecycle()
}

// Show puts every catcher on screen (top layer) or parks them all.
func (cs *Catchers) Show(on bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	target := CatcherParked
	if on {
		target = CatcherCoverTop
	}
	if cs.defaultMode == target && len(cs.modes) == 0 {
		return
	}
	cs.defaultMode = target
	clear(cs.modes)
	for _, c := range cs.live {
		c.want(target)
	}
	for c := range cs.retiring {
		c.want(target)
	}
	cs.updateRecycle()
}

// SetRecycle replaces the catchers with fresh parked ones once no menu has
// been up for d, 0 for never. kitty never shrinks a window's persist
// texture, so a catcher that covered its output keeps one that size; a new
// window gets one its own size.
func (cs *Catchers) SetRecycle(d time.Duration) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.recycle = d
	if d == 0 && cs.timer != nil {
		cs.timer.Stop()
	}
}

// recycleNow starts a replacement for every catcher; each old one stops
// once its replacement is up, or stays when the replacement fails.
func (cs *Catchers) recycleNow() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.closed || cs.anyCover() || !cs.grown {
		return
	}
	cs.grown = false
	for name, old := range cs.live {
		if !cs.backoff.allow(name) {
			continue
		}
		cs.retiring[old] = true
		go cs.handover(name, old, cs.start(name, old.mon))
	}
}

func (cs *Catchers) handover(name string, old, c *catcher) {
	select {
	case <-c.ready:
		old.stop()
	case <-c.done:
		// the replacement never came up, the old one carries on
		cs.mu.Lock()
		if cs.retiring[old] && cs.live[name] == nil && !cs.closed {
			delete(cs.retiring, old)
			cs.live[name] = old
			cs.mu.Unlock()
			return
		}
		cs.mu.Unlock()
		old.stop()
	case <-old.done:
	}
	cs.mu.Lock()
	delete(cs.retiring, old)
	cs.mu.Unlock()
}

// Close stops every catcher and waits for them.
func (cs *Catchers) Close() {
	cs.mu.Lock()
	cs.closed = true
	if cs.timer != nil {
		cs.timer.Stop()
	}
	var all []*catcher
	for _, c := range cs.live {
		all = append(all, c)
	}
	for c := range cs.retiring {
		all = append(all, c)
	}
	cs.live = make(map[string]*catcher)
	cs.retiring = make(map[*catcher]bool)
	cs.mu.Unlock()

	for _, c := range all {
		c.stop()
	}
	for _, c := range all {
		<-c.done
	}
}

// forget drops a catcher whose panel is gone, so the next SetOutputs opens
// a new one.
func (cs *Catchers) forget(name string, c *catcher) {
	cs.mu.Lock()
	if cs.live[name] == c {
		delete(cs.live, name)
	}
	cs.mu.Unlock()
}

type catcher struct {
	mon outputs.Monitor
	// state holds the latest mode asked for; older asks are dropped
	state    chan CatcherMode
	quit     chan struct{}
	quitOnce sync.Once
	// redo asks for the surface to be set again
	redo chan struct{}
	// ready closes once the panel is up
	ready chan struct{}
	done  chan struct{}
}

func newCatcher() *catcher {
	return &catcher{
		state: make(chan CatcherMode, 1),
		redo:  make(chan struct{}, 1),
		quit:  make(chan struct{}),
		ready: make(chan struct{}),
		done:  make(chan struct{}),
	}
}

func (c *catcher) reapply() {
	select {
	case c.redo <- struct{}{}:
	default:
	}
}

// want is called with Catchers.mu held, which is what keeps drain and push
// from interleaving.
func (c *catcher) want(mode CatcherMode) {
	select {
	case <-c.state:
	default:
	}
	c.state <- mode
}

func (c *catcher) stop() { c.quitOnce.Do(func() { close(c.quit) }) }

// run owns one catcher from open to close.
func (c *catcher) run(open func(outputs.Monitor) (*katnip.Panel, error), drive func(*catcher, *katnip.Panel, catcherHooks), mon outputs.Monitor, h catcherHooks, bo *Backoff, gone func()) {
	defer close(c.done)
	defer gone()

	p, err := open(mon)
	if err != nil {
		bo.failed(mon.Name, fmt.Errorf("starting the catcher: %w", err))
		return
	}
	bo.started(mon.Name)
	born := time.Now()
	close(c.ready)
	drive(c, p, h)
	bo.ended(mon.Name, time.Since(born), !c.stopped())
}

func (c *catcher) stopped() bool {
	select {
	case <-c.quit:
		return true
	default:
		return false
	}
}

// runCatcher is a catcher: transparent, unfocusable, switching between
// parked, a thin edge hover strip, and full-output click capture. It returns
// once the catcher is stopped or its panel is gone, with the panel closed.
func runCatcher(c *catcher, p *katnip.Panel, h catcherHooks) {
	defer func() { _ = p.Close() }()
	mon := c.mon

	vx, err := vaxis.New(vaxis.Options{
		WithTTY:              p.TTYName(),
		NoSignals:            true,
		EnableSGRPixels:      true,
		KittyOnly:            true,
		DisableKittyKeyboard: true,
	})
	if err != nil {
		logging.Log.Warn().Msgf("menus: the catcher on %s: %v", mon.Name, err)
		return
	}
	defer vx.Close()

	// the instance is opaque; this window alone goes see-through
	_ = p.SetOpacity(0)
	// one frame so vaxis hides the cursor, which would otherwise sit at the
	// top left of an invisible window
	vx.Window().Clear()
	vx.Render()

	mode := wire.MsgHide
	stripEdge := "top"
	hovered := false
	xPixels := 0
	pendingShrink := false
	var shrinkTimer *time.Timer
	var shrinkCh <-chan time.Time
	cancelShrink := func() {
		pendingShrink = false
		if shrinkTimer != nil {
			shrinkTimer.Stop()
			shrinkCh = nil
		}
	}
	defer cancelShrink()

	for {
		select {
		case <-c.quit:
			return
		case <-p.Done():
			logging.Log.Warn().Msgf("menus: the catcher on %s is gone", mon.Name)
			return
		case <-c.redo:
			_ = p.SetOpacity(0)
		case ev := <-vx.Events():
			switch ev := ev.(type) {
			case vaxis.Resize:
				vx.Resize(ev)
				if ev.XPixel > 0 {
					xPixels = ev.XPixel
				}
				vx.Window().Clear()
				vx.Render()
				// once kitty learns the full output width, shrink to 1px
				if pendingShrink && mode == wire.MsgStrip && ev.Cols > 1 {
					cancelShrink()
					_ = p.Configure(katnip.WithPixelSize(0, 1))
				}
			case vaxis.FocusOut:
				if mode == wire.MsgStrip && hovered {
					hovered = false
					h.strip(false, 0)
				}
			case vaxis.Mouse:
				switch mode {
				case wire.MsgShow, wire.MsgShowOverlay:
					if ev.EventType == vaxis.EventPress && DismissButton(ev.Button) {
						h.click()
					}
				case wire.MsgStrip:
					switch ev.EventType {
					case vaxis.EventLeave:
						if hovered {
							hovered = false
							h.strip(false, 0)
						}
					case vaxis.EventMotion, vaxis.EventPress:
						if !hovered {
							hovered = true
							origin := 0.5
							if xPixels > 0 {
								origin = min(max(float64(ev.XPixel)/float64(xPixels), 0), 1)
							}
							h.strip(true, origin)
						}
					}
				}
			case vaxis.QuitEvent:
				return
			}
		case <-shrinkCh:
			if pendingShrink && mode == wire.MsgStrip {
				cancelShrink()
				_ = p.Configure(katnip.WithPixelSize(0, 1))
			}
		case m := <-c.state:
			cancelShrink()
			hovered = false
			mode = m.msgType()
			switch mode {
			case wire.MsgShow:
				coverOutput(p, katnip.LayerTop)
			case wire.MsgShowOverlay:
				coverOutput(p, katnip.LayerOverlay)
			case wire.MsgHide:
				parkCatcher(p, mon, katnip.LayerTop)
			case wire.MsgHideOverlay:
				parkCatcher(p, mon, katnip.LayerOverlay)
			case wire.MsgStrip:
				if h.stripEdge != nil {
					stripEdge = h.stripEdge()
				}
				if cols, _ := vx.Window().Size(); cols > 1 {
					stripCatcher(p, stripEdge, katnip.WithPixelSize(0, 1))
				} else {
					// kitty keeps stale 1-col grid if resized straight to 1px
					stripCatcher(p, stripEdge, katnip.WithLines(1))
					pendingShrink = true
					if shrinkTimer == nil {
						shrinkTimer = time.NewTimer(150 * time.Millisecond)
					} else {
						shrinkTimer.Reset(150 * time.Millisecond)
					}
					shrinkCh = shrinkTimer.C
				}
			}
		}
	}
}

// DismissButton is a click; the wheel scrolls past an open menu.
func DismissButton(b vaxis.MouseButton) bool {
	return b == vaxis.MouseLeftButton || b == vaxis.MouseMiddleButton || b == vaxis.MouseRightButton
}

// coverOutput stretches the catcher over its output. exclusive zone 0 keeps it
// off the bar: the compositor moves it clear of other surfaces' zones, and
// kitty would pick -1 for a centre panel otherwise.
func coverOutput(p *katnip.Panel, layer katnip.Layer) {
	_ = p.Configure(
		katnip.WithEdge(katnip.EdgeCenter),
		katnip.WithLayer(layer),
		katnip.WithMargins(0, 0, 0, 0),
		katnip.WithExclusiveZone(0),
	)
}

func parkCatcher(p *katnip.Panel, mon outputs.Monitor, layer katnip.Layer) {
	_ = p.Configure(
		katnip.WithEdge(katnip.EdgeNone),
		katnip.WithLayer(layer),
		katnip.WithPosition(parkX(mon), 0),
		katnip.WithLines(1),
		katnip.WithColumns(1),
	)
}

// stripCatcher lays the catcher along the bar's edge on overlay; exclusive
// zone -1 lets it sit at the very edge instead of past the bar's zone.
func stripCatcher(p *katnip.Panel, edge string, size katnip.Option) {
	e := katnip.EdgeTop
	if edge == "bottom" {
		e = katnip.EdgeBottom
	}
	_ = p.Configure(
		katnip.WithEdge(e),
		katnip.WithLayer(katnip.LayerOverlay),
		size,
		katnip.WithMargins(0, 0, 0, 0),
		katnip.WithExclusiveZone(-1),
	)
}
