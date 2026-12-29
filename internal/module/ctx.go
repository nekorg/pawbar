// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"go.rockorager.dev/vaxis"
)

// Host is the runtime side of a module context. It is implemented by
// pawbar's core; module authors never touch it.
type Host interface {
	Name() string
	Logf(format string, args ...any)
	// SetState flips a state on the module instance and schedules a
	// restyle/redraw.
	SetState(name string, on bool)
	// States returns the currently active state names.
	States() []string
	// Block returns the style/format Block resolved for the currently
	// active states.
	Block() Block
	// Refresh schedules a redraw outside of the automatic
	// after-every-hook redraw.
	Refresh()
	// Go runs fn on a runtime-tracked helper goroutine, for blocking
	// one-shots (launching a menu, an exec). fn must not touch module
	// state; deliver results back through a source or verb.
	Go(fn func())
	// SubscriptionAdded is called whenever On registers a subscription;
	// the runtime opens it (immediately if the module is already
	// running).
	SubscriptionAdded(s *Subscription)
	// Menus opens menus on the bar the module lives on, owned by this
	// instance.
	Menus() menu.Menus
	// Monitor returns the bar's monitor as it is now.
	Monitor() Monitor
	// IconBox is the logical px side of the square a span-column icon is
	// drawn into, 0 until the terminal reports its cell size.
	IconBox(span int, region string) int
	// CellSize is the logical px size of one bar cell, 0s until the
	// terminal reports it.
	CellSize() (w, h float64)
}

// Monitor is the output a bar sits on. Lengths are compositor-logical units
// unless they say otherwise, the same units panels and menus are placed in.
type Monitor struct {
	// Name is the output name (e.g. "DP-1"), "" on the fallback bar pawbar
	// starts when it cannot list monitors.
	Name, Description       string
	X, Y                    int // position in the layout
	Width, Height           int
	PixelWidth, PixelHeight int // physical mode size
	Scale                   float64
	Primary                 bool
}

// Ctx is a module instance's handle to the runtime. It is only valid on
// the module goroutine (inside Init, hooks, and source handlers).
type CtxCore struct {
	host     Host
	opts     any
	verbs    map[string]func(VerbArgs) error
	effects  []*Effect
	fxc      *effects.Instances
	declared map[string]bool
	teardown []func()
}

// NewCtx builds a module context. Runtime use.
func NewCtxCore(host Host, opts any) *CtxCore {
	return &CtxCore{host: host, opts: opts, verbs: make(map[string]func(VerbArgs) error)}
}

// Menus opens menus on this module's bar.
func (c *CtxCore) Menus() menu.Menus { return c.host.Menus() }

// Monitor returns this module's bar's monitor. It is always current, so
// read it when needed rather than caching it across a mode change.
func (c *CtxCore) Monitor() Monitor { return c.host.Monitor() }

// IconBox is the logical px side of the square a span-column icon is drawn
// into, 0 until the terminal reports its cell size. every module on the bar
// is re-rendered when it changes, so read it in Render instead of caching.
func (c *CtxCore) IconBox(span int, region string) int { return c.host.IconBox(span, region) }

// CellSize is the logical px size of one bar cell, 0s until the terminal
// reports it. like IconBox, read it in Render.
func (c *CtxCore) CellSize() (w, h float64) { return c.host.CellSize() }

// ColorHost is a Host that can ask kitty about its palette.
type ColorHost interface {
	RGB(c vaxis.Color) (rgb vaxis.Color, known bool)
}

// RGB is c as the terminal shows it. known is false until kitty has
// answered, which renders the module again.
func (c *CtxCore) RGB(col vaxis.Color) (rgb vaxis.Color, known bool) {
	if len(col.Params()) == 3 {
		return col, true
	}
	if h, ok := c.host.(ColorHost); ok {
		return h.RGB(col)
	}
	return StockRGB(col), true
}

// Name returns the module's registered name.
func (c *CtxCore) Name() string { return c.host.Name() }

// Log writes to the pawbar log, prefixed with the module name.
func (c *CtxCore) Log(format string, args ...any) { c.host.Logf(format, args...) }

// Options returns the module's resolved options struct: the pointer type
// Def.Options returned, populated with theme defaults, the user's config
// and any active state overrides. Type-assert it once per use:
//
//	opts := ctx.Options().(*Options)
//
// The runtime swaps the value when active states or config change (see
// StateObserver / Reconfigurer), so don't cache it across hooks.
func (c *CtxCore) Options() any { return c.opts }

// SetOptions replaces the resolved options. Runtime use.
func (c *CtxCore) SetOptions(opts any) { c.opts = opts }

// Core returns c, so *CtxCore and every *Ctx[O] are a Context.
func (c *CtxCore) Core() *CtxCore { return c }

// Declare lists the states the module may set. Runtime use.
func (c *CtxCore) Declare(states []StateDef) {
	c.declared = make(map[string]bool, len(states))
	for _, s := range states {
		c.declared[s.Name] = true
	}
}

func (c *CtxCore) setDeclared(name string, on bool) {
	if !c.declared[name] {
		panic(fmt.Sprintf("module %s: state %q is not in Def.States", c.Name(), name))
	}
	c.host.SetState(name, on)
}

// OnTeardown queues fn to run when the instance stops, after its Stop
// hook, last queued first. Service handles use it to release themselves.
func (c *CtxCore) OnTeardown(fn func()) { c.teardown = append(c.teardown, fn) }

// Teardown runs what OnTeardown queued. Runtime use.
func (c *CtxCore) Teardown() {
	for i := len(c.teardown) - 1; i >= 0; i-- {
		c.teardown[i]()
	}
	c.teardown = nil
}

// States returns the active state names.
func (c *CtxCore) States() []string { return c.host.States() }

// ActiveBlock returns the style/format Block resolved for the active
// states. This is how clock reads the effective format to derive its tick.
func (c *CtxCore) ActiveBlock() Block { return c.host.Block() }

// EntryHost is a Host that knows which config entry it runs.
type EntryHost interface {
	// EntryKey tells config entries apart. The bars of all monitors that
	// show the same entry agree on it.
	EntryKey() string
	// BaseOptions are the options with no state active.
	BaseOptions() any
}

// Entry returns the host's EntryHost, nil when it has none. Runtime use.
func (c *CtxCore) Entry() EntryHost {
	e, _ := c.host.(EntryHost)
	return e
}

// Refresh schedules an extra redraw. Rarely needed: every hook and source
// delivery is followed by an automatic render.
func (c *CtxCore) Refresh() { c.host.Refresh() }

// Go runs fn on a runtime-tracked helper goroutine for blocking one-shot
// work. fn must not touch module state directly.
func (c *CtxCore) Go(fn func()) { c.host.Go(fn) }

// HandleVerb binds a verb's implementation. Runtime use.
func (c *CtxCore) HandleVerb(name string, fn func(VerbArgs) error) {
	c.verbs[name] = fn
}

// Verb looks up a bound verb implementation. Runtime use.
func (c *CtxCore) Verb(name string) (func(VerbArgs) error, bool) {
	fn, ok := c.verbs[name]
	return fn, ok
}

func (c *CtxCore) addSubscription(s *Subscription) { c.host.SubscriptionAdded(s) }
