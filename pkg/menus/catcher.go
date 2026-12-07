// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"fmt"
	"io"
	l "log"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/codelif/outputs"
	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"go.rockorager.dev/vaxis"
)

// a catcher is an invisible panel over an output, under the menus and clear
// of the bar. layer-shell has no event for a click outside a surface, so
// something has to be there to be clicked.

const catcherInstance = "pawcatch"

// catcherConfig parks a catcher the way a spare is parked: mapped, off the
// right edge of its output. menus sit on the overlay layer, so a catcher
// never comes up over one whatever order they mapped in.
func catcherConfig(mon outputs.Monitor) katnip.Config {
	cfg := katnip.Config{
		Position:    katnip.Vector{X: 100000, Y: 0},
		Size:        katnip.Vector{X: 1, Y: 1},
		Edge:        katnip.EdgeNone,
		Layer:       katnip.LayerTop,
		FocusPolicy: katnip.FocusNotAllowed,
	}
	if mon.Name != "" {
		cfg.OutputName = mon.Name
		if mon.ScaledWidth > 0 {
			cfg.Position.X = mon.ScaledWidth + offScreenMargin
		}
		cfg.Env = monitor.WithOutput(nil, mon.Name)
	}
	return cfg
}

// CatcherSpawner puts catchers in the shared instance. they go see-through by
// setting their own opacity, hence dynamic_background_opacity on the instance.
func CatcherSpawner(host *katnip.Host) func(outputs.Monitor) (*katnip.Panel, error) {
	return func(mon outputs.Monitor) (*katnip.Panel, error) {
		p := host.NewPanel(catcherInstance, catcherConfig(mon))
		if err := p.Start(); err != nil {
			return nil, err
		}
		return p, nil
	}
}

// spawnCatcherPanel gives a catcher its own kitty, see-through from the start.
func spawnCatcherPanel(mon outputs.Monitor) (*katnip.Panel, error) {
	cfg := catcherConfig(mon)
	cfg.ConfigFile = "NONE"
	cfg.KittyOverrides = append(slices.Clone(PanelOverrides), "background_opacity=0")
	p := katnip.NewPanel(catcherInstance, cfg)
	if err := p.Start(); err != nil {
		return nil, err
	}
	return p, nil
}

// RecycleAfter is how long menus stay closed before catchers are recycled,
// see SetRecycle.
const RecycleAfter = 5 * time.Second

// Catchers keeps one catcher per output with a bar and shows them all while
// any bar has a menu up.
type Catchers struct {
	mu      sync.Mutex
	spawn   func(outputs.Monitor) (*katnip.Panel, error)
	live    map[string]*catcher
	outputs []string
	shown   bool
	closed  bool

	// recycling: catchers being replaced, still shown with the rest until
	// their replacement is up
	retiring map[*catcher]bool
	recycle  time.Duration
	// the catchers covered their outputs since the last recycle
	grown bool
	timer *time.Timer

	onClick  func()
	monitors func() ([]outputs.Monitor, error)
}

// NewCatchers starts with a kitty per catcher; Rehost moves them into a
// shared instance. onClick runs on a catcher's reader goroutine.
func NewCatchers(onClick func()) *Catchers {
	return &Catchers{
		spawn:    spawnCatcherPanel,
		live:     make(map[string]*catcher),
		retiring: make(map[*catcher]bool),
		onClick:  onClick,
		monitors: outputs.GetMonitors,
	}
}

// SetOutputs names the outputs with a bar. it runs on every reconcile, so it
// is also what brings back a catcher that died.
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
	spawn := cs.spawn
	cs.mu.Unlock()

	for _, c := range stale {
		c.stop()
	}
	if len(missing) == 0 || spawn == nil {
		return
	}

	mons, err := cs.monitors()
	if err != nil {
		logging.Log.Debug().Msgf("menus: monitor query for catchers failed: %v", err)
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.closed || cs.spawn == nil {
		return
	}
	for _, name := range missing {
		if cs.live[name] != nil {
			continue
		}
		mon, ok := findMonitor(mons, name)
		if !ok {
			continue
		}
		cs.start(name, mon)
	}
}

// start runs a new catcher for the output. cs.mu is held.
func (cs *Catchers) start(name string, mon outputs.Monitor) *catcher {
	c := newCatcher()
	c.mon = mon
	cs.live[name] = c
	c.want(cs.shown)
	go c.run(cs.spawn, mon, cs.onClick, func() { cs.forget(name, c) })
	return c
}

// Show puts every catcher on screen or parks them all.
func (cs *Catchers) Show(on bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.shown == on {
		return
	}
	cs.shown = on
	for _, c := range cs.live {
		c.want(on)
	}
	for c := range cs.retiring {
		c.want(on)
	}
	if on {
		cs.grown = true
		if cs.timer != nil {
			cs.timer.Stop()
		}
	} else if cs.grown && cs.recycle > 0 {
		if cs.timer == nil {
			cs.timer = time.AfterFunc(cs.recycle, cs.recycleNow)
		} else {
			cs.timer.Reset(cs.recycle)
		}
	}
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
	if cs.closed || cs.shown || !cs.grown || cs.spawn == nil {
		return
	}
	cs.grown = false
	for name, old := range cs.live {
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

// Rehost moves the catchers to a new source of panels, or suspends them with
// nil. the old ones went down with their instance or are stopped here.
func (cs *Catchers) Rehost(spawn func(outputs.Monitor) (*katnip.Panel, error)) {
	cs.mu.Lock()
	cs.spawn = spawn
	stale := cs.live
	cs.live = make(map[string]*catcher)
	retiring := cs.retiring
	cs.retiring = make(map[*catcher]bool)
	names := cs.outputs
	cs.mu.Unlock()

	for _, c := range stale {
		c.stop()
	}
	for c := range retiring {
		c.stop()
	}
	cs.SetOutputs(names)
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

// forget drops a catcher whose process is gone, so the next SetOutputs
// spawns a new one.
func (cs *Catchers) forget(name string, c *catcher) {
	cs.mu.Lock()
	if cs.live[name] == c {
		delete(cs.live, name)
	}
	cs.mu.Unlock()
}

func findMonitor(mons []outputs.Monitor, name string) (outputs.Monitor, bool) {
	for _, m := range mons {
		if m.Name == name {
			return m, true
		}
	}
	return outputs.Monitor{}, false
}

type catcher struct {
	mon outputs.Monitor
	// state holds the latest visibility asked for; older asks are dropped
	state    chan bool
	quit     chan struct{}
	quitOnce sync.Once
	// ready closes once the panel is up
	ready chan struct{}
	done  chan struct{}
}

func newCatcher() *catcher {
	return &catcher{
		state: make(chan bool, 1),
		quit:  make(chan struct{}),
		ready: make(chan struct{}),
		done:  make(chan struct{}),
	}
}

// want is called with Catchers.mu held, which is what keeps drain and push
// from interleaving.
func (c *catcher) want(on bool) {
	select {
	case <-c.state:
	default:
	}
	c.state <- on
}

func (c *catcher) stop() { c.quitOnce.Do(func() { close(c.quit) }) }

// run owns one catcher process from spawn to reap.
func (c *catcher) run(spawn func(outputs.Monitor) (*katnip.Panel, error), mon outputs.Monitor, onClick func(), gone func()) {
	defer close(c.done)
	defer gone()

	p, err := spawn(mon)
	if err != nil {
		logging.Log.Warn().Msgf("menus: starting the catcher on %s: %v", mon.Name, err)
		return
	}
	close(c.ready)

	exited := make(chan struct{})
	go func() {
		p.Wait()
		// ends the stream, which is what lets the reader below return
		p.EndStream()
		close(exited)
	}()
	read := make(chan struct{})
	go func() {
		defer close(read)
		dec := cbor.NewDecoder(p.Reader())
		for {
			var m wire.Msg
			if err := dec.Decode(&m); err != nil {
				return
			}
			if m.Type == wire.MsgClicked {
				onClick()
			}
		}
	}()
	defer func() {
		<-read
		p.Close()
	}()

	enc := cbor.NewEncoder(p.Writer())
	for {
		select {
		case on := <-c.state:
			t := wire.MsgHide
			if on {
				t = wire.MsgShow
			}
			if err := enc.Encode(wire.Msg{Type: t}); err != nil {
				logging.Log.Debug().Msgf("menus: telling the catcher on %s: %v", mon.Name, err)
			}
		case <-c.quit:
			p.Stop()
			select {
			case <-exited:
			case <-time.After(closeWait):
				p.Kill()
				<-exited
			}
			return
		case <-exited:
			logging.Log.Warn().Msgf("menus: the catcher on %s exited", mon.Name)
			return
		}
	}
}

// runCatcher is the catcher process: transparent, unfocusable, parked until
// told to cover its output, and reporting every button press while it does.
func runCatcher(k *katnip.Kitty, rw io.ReadWriter) int {
	l.SetOutput(io.Discard)

	vx, err := vaxis.New(vaxis.Options{
		WithTTY:              os.Stdout.Name(),
		KittyOnly:            true,
		DisableKittyKeyboard: true,
	})
	if err != nil {
		return 1
	}
	defer vx.Close()
	k.SetWriter(vx.ControlWriter())

	// in a shared instance this is the only way one window goes see-through.
	// in its own kitty it is already at 0 and kitty refuses this, harmlessly.
	k.SetOpacity(0)
	// one frame so vaxis hides the cursor, which would otherwise sit at the
	// top left of an invisible window
	vx.Window().Clear()
	vx.Render()

	if rw == nil {
		return 1
	}
	enc := cbor.NewEncoder(rw)
	ctrl := make(chan wire.Msg, 4)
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

	shown := false
	for {
		select {
		case ev := <-vx.Events():
			switch ev := ev.(type) {
			case vaxis.Resize:
				vx.Resize(ev)
				vx.Window().Clear()
				vx.Render()
			case vaxis.Mouse:
				if shown && ev.EventType == vaxis.EventPress && DismissButton(ev.Button) {
					_ = enc.Encode(wire.Msg{Type: wire.MsgClicked, ItemID: -1})
				}
			case vaxis.QuitEvent:
				return 0
			}
		case m, ok := <-ctrl:
			if !ok {
				return 0
			}
			switch m.Type {
			case wire.MsgShow:
				shown = true
				// a config reload of the instance puts opacity back to 1
				k.SetOpacity(0)
				coverOutput(k)
			case wire.MsgHide:
				shown = false
				parkCatcher(k)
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
func coverOutput(k *katnip.Kitty) {
	k.Dispatch("resize-os-window", map[string]any{
		"action":      "os-panel",
		"incremental": true,
		"os_panel": []string{
			"edge=center",
			"margin-left=0",
			"margin-top=0",
			"margin-right=0",
			"margin-bottom=0",
			"exclusive-zone=0",
			"override-exclusive-zone=yes",
		},
	})
}

func parkCatcher(k *katnip.Kitty) {
	x := offScreenMargin
	if mon, ok := monitor.Info(); ok && mon.ScaledWidth > 0 {
		x = mon.ScaledWidth + offScreenMargin
	}
	k.Dispatch("resize-os-window", map[string]any{
		"action":      "os-panel",
		"incremental": true,
		"os_panel": []string{
			"edge=none",
			fmt.Sprintf("margin-left=%d", x),
			"margin-top=0",
			"lines=1",
			"columns=1",
		},
	})
}
