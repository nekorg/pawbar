// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package core

import (
	"image"
	"sync"
	"sync/atomic"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/rs/zerolog"
	"go.rockorager.dev/vaxis"
)

// Side indexes the three bar anchors.
type Side int

const (
	Left Side = iota
	Middle
	Right
)

// Update is a module's fresh render snapshot, addressed by slot.
type Update struct {
	Side   Side
	Index  int
	Levels [][]module.Segment
}

// Widest returns the module's output at its fullest detail level, which is
// what it draws when the bar has room for everything.
func (u Update) Widest() []module.Segment {
	if len(u.Levels) == 0 {
		return nil
	}
	return u.Levels[0]
}

// Engine owns all runners and routes input to them. Its exported methods
// are meant for the single main loop goroutine.
type Engine struct {
	log     zerolog.Logger
	updates chan Update

	// mu guards sides for the one cross-goroutine reader (push, from
	// runner goroutines); all mutation happens on the main goroutine.
	mu    sync.RWMutex
	sides [3][]*runner

	restarts chan SlotRef

	hover       *runner
	hoverRegion string
	pressed     *runner
	hovers      hovers

	// read by runners; swapped via SetEffects or ApplyEffects
	effects     atomic.Pointer[effects.Set]
	factory     func(*config.Instance) module.Instance
	vars        atomic.Pointer[map[string]string]
	barFont     atomic.Pointer[module.FontSpec]
	rows        atomic.Int32
	pixelLayout atomic.Bool
	env         Env
}

// Env is what modules can reach of the bar they live on.
type Env struct {
	// Menus returns the menu opener for one module instance. owner tells
	// instances apart for toggling; spawn runs blocking work off the
	// module goroutine.
	Menus func(owner any, spawn func(func())) menu.Menus
	// MenuUp is who owns the open menu, nil for nobody, and whether it
	// stays open without the pointer.
	MenuUp func() (owner any, stays bool)
	// PointerOn says which menu owner the pointer is on, nil for none.
	PointerOn func(owner any)
	// Box is the pixel box of an item of a slot, or of all of it. Called on
	// the main goroutine.
	Box func(side Side, idx int, region string) image.Rectangle
	// Notify sends a desktop notification; called from runner goroutines.
	Notify func(text string)
	// Monitor returns the bar's monitor as it is now.
	Monitor func() module.Monitor
	// IconBox backs module.CtxCore.IconBox; called from runner goroutines.
	IconBox func(span, rows int, pads ...module.Box) int
	// CellSize backs module.CtxCore.CellSize; called from runner goroutines.
	CellSize func() (w, h float64)
	// RGB backs module.CtxCore.RGB; called from runner goroutines.
	RGB func(vaxis.Color) (rgb vaxis.Color, known bool)
}

// Vars returns the active theme variable map (without leading @).
func (e *Engine) Vars() map[string]string {
	if p := e.vars.Load(); p != nil {
		return *p
	}
	return nil
}

// DefaultFont returns the bar-wide proportional/custom font if active, or nil.
func (e *Engine) DefaultFont() *module.FontSpec {
	p := e.barFont.Load()
	if p == nil || !p.Proportional {
		return nil
	}
	return p
}

// SetEffects gives modules the effects the bar's pipeline holds. Call it
// before Start; nil, the default, makes every effect handle inert.
func (e *Engine) SetEffects(s *effects.Set) { e.effects.Store(s) }

// ApplyEffects swaps the active effect set on a running engine and nudges
// every live runner to rebind module handles and re-render with config effects.
func (e *Engine) ApplyEffects(s *effects.Set) {
	e.effects.Store(s)
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, side := range e.sides {
		for _, r := range side {
			r.post(func() {
				r.cfgFx = nil
				clear(r.fxWarned)
				if r.ctx != nil {
					r.ctx.RebindEffects()
				}
			})
		}
	}
}

// overrides module instantiation for deterministic preview fixtures.
func (e *Engine) SetModuleFactory(fn func(*config.Instance) module.Instance) { e.factory = fn }

// finds the first slot matching name (or name#n for the nth occurrence, 1-based).
func (e *Engine) FindSlot(name string) (Side, int, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	target := name
	want := 1
	if i := len(name) - 1; i > 0 {
		for i > 0 && name[i] >= '0' && name[i] <= '9' {
			i--
		}
		if i > 0 && name[i] == '#' && i < len(name)-1 {
			n := 0
			for _, ch := range name[i+1:] {
				n = n*10 + int(ch-'0')
			}
			if n > 0 {
				target = name[:i]
				want = n
			}
		}
	}
	seen := 0
	for s, side := range e.sides {
		for idx, r := range side {
			if r.in().Name == target {
				seen++
				if seen == want {
					return Side(s), idx, true
				}
			}
		}
	}
	return 0, 0, false
}

// New builds an engine for a compiled bar. Call Start to launch modules.
func New(bar *config.Bar, log zerolog.Logger, env Env) *Engine {
	e := &Engine{
		log:      log,
		env:      env,
		updates:  make(chan Update, 64),
		restarts: make(chan SlotRef, 16),
	}
	if bar.Vars != nil {
		v := bar.Vars
		e.vars.Store(&v)
	}
	if bar.Settings.Font.Proportional {
		f := bar.Settings.Font
		e.barFont.Store(&f)
	}
	e.hovers.switching = bar.Settings.Menus.SwitchOnHover
	e.rows.Store(int32(max(bar.Settings.Layout.Rows, 1)))
	e.pixelLayout.Store(bar.Settings.Text.Rasterize.PixelLayout())
	build := func(side Side, insts []*config.Instance) []*runner {
		rs := make([]*runner, len(insts))
		for i, inst := range insts {
			rs[i] = newRunner(e, side, i, inst)
		}
		return rs
	}
	e.sides[Left] = build(Left, bar.Left)
	e.sides[Middle] = build(Middle, bar.Middle)
	e.sides[Right] = build(Right, bar.Right)
	return e
}

// SlotCounts returns the number of slots per side, for layout setup.
func (e *Engine) SlotCounts() (l, m, r int) {
	return len(e.sides[Left]), len(e.sides[Middle]), len(e.sides[Right])
}

// JoinSlots reports, per side, the join entry at each slot, nil for a
// module. Indexing matches SlotCounts / the snapshot tables.
func (e *Engine) JoinSlots() (l, m, r []*config.Join) {
	joins := func(side Side) []*config.Join {
		s := e.sides[side]
		out := make([]*config.Join, len(s))
		for i, run := range s {
			out[i] = run.in().Join
		}
		return out
	}
	return joins(Left), joins(Middle), joins(Right)
}

// SlotGroups returns each slot's enclosing group ID chain (outer to inner).
func (e *Engine) SlotGroups() [3][][]int {
	var out [3][][]int
	for s := range e.sides {
		side := e.sides[s]
		g := make([][]int, len(side))
		for i, run := range side {
			g[i] = run.in().Groups
		}
		out[s] = g
	}
	return out
}

// SlotHandlesButton reports whether the leaf slot handles btn directly (via on: or MouseHandler).
func (e *Engine) SlotHandlesButton(side Side, idx int, btn string) bool {
	r := e.runnerAt(side, idx)
	if r == nil || r.broken.Load() {
		return false
	}
	if r.hooks.Mouse != nil {
		return true
	}
	return len(r.in().On[btn]) > 0
}

// SlotPriorities reports each slot's degrade order for the layout: the
// lowest steps down its format ladder first when space runs short.
// Indexing matches SlotCounts.
func (e *Engine) SlotPriorities() (l, m, r []int) {
	ranks := func(side Side) []int {
		s := e.sides[side]
		out := make([]int, len(s))
		for i, run := range s {
			out[i] = run.in().Priority
		}
		return out
	}
	return ranks(Left), ranks(Middle), ranks(Right)
}

// Updates delivers render snapshots; the main loop drains it.
func (e *Engine) Updates() <-chan Update { return e.updates }

// Snapshots invokes fn with every slot's last published segments. The
// main loop uses it to reseed the layout after a reload rebuilt the slot
// tables: kept runners only push updates when their output changes, so
// without reseeding they would stay blank until their next event.
func (e *Engine) Snapshots(fn func(side Side, idx int, levels [][]module.Segment)) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for s, side := range e.sides {
		for i, r := range side {
			r.segsMu.Lock()
			segs := r.lastSegs
			r.segsMu.Unlock()
			if segs != nil {
				fn(Side(s), i, segs)
			}
		}
	}
}

// Start launches every runner; initial snapshots arrive on Updates.
func (e *Engine) Start() {
	for _, side := range e.sides {
		for _, r := range side {
			r.start()
		}
	}
}

// Stop tears all runners down (reverse order, so rightmost disappears
// first; cosmetic, but deterministic).
func (e *Engine) Stop() {
	for _, side := range e.sides {
		for i := len(side) - 1; i >= 0; i-- {
			side[i].stop()
		}
	}
}

// Refresh re-renders every runner, for bar geometry modules read instead
// of subscribe to.
func (e *Engine) Refresh() {
	for _, side := range e.sides {
		for _, r := range side {
			r.postNudge()
		}
	}
}

// Wake broadcasts resume-from-suspend to every runner's sources.
func (e *Engine) Wake() {
	for _, side := range e.sides {
		for _, r := range side {
			r.wake()
		}
	}
}

// push delivers a runner's snapshot, dropping it when the runner is no
// longer the live occupant of its slot (stale post-reload publishes).
func (e *Engine) push(r *runner, u Update) {
	e.mu.RLock()
	s := e.sides[u.Side]
	live := u.Index < len(s) && s[u.Index] == r
	e.mu.RUnlock()
	if !live {
		return
	}
	select {
	case e.updates <- u:
	case <-r.done:
	}
}

func (e *Engine) runnerAt(side Side, idx int) *runner {
	s := e.sides[side]
	if idx < 0 || idx >= len(s) {
		return nil
	}
	return s[idx]
}

// Interactive reports whether clicking or scrolling the slot does anything:
// it has an `on:` binding for a button, or the module handles the mouse
// itself. Hover bindings do not count.
func (e *Engine) Interactive(side Side, idx int) bool {
	r := e.runnerAt(side, idx)
	if r == nil || r.broken.Load() {
		return false
	}
	if r.hooks.Mouse != nil {
		return true
	}
	for btn, acts := range r.in().On {
		if btn != "hover" && len(acts) > 0 {
			return true
		}
	}
	return false
}

// PointerLeft handles the pointer leaving the bar entirely.
func (e *Engine) PointerLeft() {
	e.setHover(nil, "")
}

// clearPointer forgets hover/pressed references to a runner about to be
// stopped or replaced.
func (e *Engine) clearPointer(r *runner) {
	if e.hover == r {
		e.hover, e.hoverRegion = nil, ""
		e.hovers.waiting = nil
		e.pointerOn(nil)
	}
	if e.pressed == r {
		e.pressed = nil
	}
}

// Mouse routes a vaxis mouse event to the slot under the pointer.
// hitOK=false means the pointer is over empty bar space.
func (e *Engine) Mouse(side Side, idx int, region string, ev vaxis.Mouse, hitOK bool) {
	var cur *runner
	if hitOK {
		cur = e.runnerAt(side, idx)
	}
	e.PointerAt(ev.XPixel, ev.YPixel)
	e.setHover(cur, region)
	if cur == nil || cur.broken.Load() {
		return
	}

	switch ev.EventType {
	case vaxis.EventPress:
		btn := buttonName(ev)
		if btn == "" {
			return
		}
		if isScroll(btn) {
			// a wheel click without detailed reports: one whole step
			e.scroll(cur, btn, region, ev.Col, ev.XPixel, ev.YPixel, 0, 1)
			return
		}
		e.hovers.dropMenus()
		// bindings fire from Click, once the click is known to be one
		e.setPressed(cur, true)
		e.postMouse(cur, ev, btn, "press", region)
	case vaxis.EventRelease:
		e.setPressed(cur, false)
		if btn := buttonName(ev); btn != "" && !isScroll(btn) {
			e.postMouse(cur, ev, btn, "release", region)
		}
	case vaxis.EventMotion:
		e.postMotion(cur, ev, region)
	}
}

func (e *Engine) setHover(cur *runner, region string) {
	prev, prevRegion := e.hover, e.hoverRegion
	if prev == cur && prevRegion == region {
		return
	}
	e.hover, e.hoverRegion = cur, region
	if prev != cur {
		e.hovers.waiting = nil
		e.pointerOn(cur)
	}

	if prev != nil && prev != cur {
		if e.pressed == prev {
			e.setPressed(prev, false)
		}
		prev.post(func() {
			prev.hoverRegion = ""
			prev.setState(config.HoverState, false)
			if prev.hooks.Hover != nil {
				prev.hooks.Hover(prev.ctx, false, prevRegion)
			}
		})
		e.runActionsOff(prev)
	}
	if cur != nil && (cur != prev || region != prevRegion) && !cur.broken.Load() {
		entered := cur != prev
		cur.post(func() {
			cur.hoverRegion = region
			cur.setState(config.HoverState, true)
			if cur.hooks.Hover != nil {
				cur.hooks.Hover(cur.ctx, true, region)
			}
		})
		if entered {
			e.startHover(cur, region)
		}
	}
}

func (e *Engine) setPressed(r *runner, on bool) {
	if on {
		e.pressed = r
	} else if e.pressed == r {
		e.pressed = nil
	} else if !on {
		return
	}
	region := ""
	if on {
		region = e.hoverRegion
	}
	r.post(func() {
		r.pressRegion = region
		r.setState(config.PressedState, on)
	})
}

func (e *Engine) box(r *runner, region string) image.Rectangle {
	if e.env.Box == nil {
		return image.Rectangle{}
	}
	s := r.slot()
	return e.env.Box(s.Side, s.Index, region)
}

func (e *Engine) postMouse(r *runner, ev vaxis.Mouse, btn, kind, region string) {
	if r.hooks.Mouse == nil {
		return
	}
	m := module.Mouse{
		Button: btn,
		Kind:   kind,
		Region: region,
		Col:    ev.Col,
		XPixel: ev.XPixel,
		YPixel: ev.YPixel,
		Module: e.box(r, region),
	}
	r.post(func() {
		if r.hooks.Mouse != nil {
			r.hooks.Mouse(r.ctx, m)
		}
	})
}

// Motion passes on the pointer moving within the item it was on already.
func (e *Engine) Motion(side Side, idx int, region string, ev vaxis.Mouse) {
	if r := e.runnerAt(side, idx); r != nil && !r.broken.Load() {
		e.postMotion(r, ev, region)
	}
}

// postMotion keeps one motion queued at most, a busy module gets the newest.
func (e *Engine) postMotion(r *runner, ev vaxis.Mouse, region string) {
	if !r.hooks.Motion || r.hooks.Mouse == nil {
		return
	}
	m := &module.Mouse{Kind: "motion", Region: region, Col: ev.Col, XPixel: ev.XPixel, YPixel: ev.YPixel, Module: e.box(r, region)}
	if r.motion.Swap(m) != nil {
		return
	}
	r.post(func() {
		if m := r.motion.Swap(nil); m != nil {
			r.hooks.Mouse(r.ctx, *m)
		}
	})
}

func buttonName(ev vaxis.Mouse) string {
	switch ev.Button {
	case vaxis.MouseLeftButton:
		return "left"
	case vaxis.MouseRightButton:
		return "right"
	case vaxis.MouseMiddleButton:
		return "middle"
	case vaxis.MouseWheelUp:
		return "scroll-up"
	case vaxis.MouseWheelDown:
		return "scroll-down"
	case 66:
		return "scroll-left"
	case 67:
		return "scroll-right"
	default:
		return ""
	}
}

func isScroll(btn string) bool {
	return len(btn) > 7 && btn[:7] == "scroll-"
}
