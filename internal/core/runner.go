// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// Package core is pawbar's module runtime: it owns every module's
// goroutine, event delivery, state resolution, redraw pipeline and
// lifecycle. Module authors never see any of this; they write against
// internal/module.
package core

import (
	"errors"
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

const (
	mailboxCap    = 16
	stopTimeout   = 2 * time.Second
	panicParkTime = 10 * time.Second
	settleLimit   = 8
)

// runner drives one module instance. Every hook, source delivery, verb and
// state change executes on its single goroutine via the mailbox.
type runner struct {
	eng *Engine
	// pos is the slot, side<<32 | index; reload moves runners matched by
	// id while their goroutine publishes
	pos atomic.Uint64
	// inst is swapped on hot reload (runner goroutine) and read from both
	// the runner and the main goroutine; access it through in().
	inst atomic.Pointer[config.Instance]

	mod   module.Instance
	hooks module.Hooks
	ctx   *module.CtxCore

	mailbox  chan func()
	done     chan struct{}
	doneOnce sync.Once
	loopWG   sync.WaitGroup

	subsMu sync.Mutex
	subs   []*module.Subscription
	open   bool // subscriptions may be opened (loop is running)

	// broken is set by the runner goroutine (or start) and read by the
	// engine to gate input routing.
	broken atomic.Bool

	// pending carries a hot-reload config swap to the runner goroutine
	// without a blocking post (the mailbox may be full mid-reload).
	pending atomic.Pointer[pendingConfig]

	// Everything below is touched only on the runner goroutine.
	active      []string
	statesDirty bool
	// the item under the pointer and the one held down, by segment region
	hoverRegion string
	pressRegion string
	brokenMsg   string
	lastPanic   time.Time
	cfgFx       *effects.Instances
	fxWarned    map[string]bool
	prevCfgFx   map[string]bool

	segsMu   sync.Mutex
	lastSegs [][]module.Segment

	// scroll built up while the runner was busy, see Engine.scroll
	scrollMu     sync.Mutex
	scrollQueued map[string]scrollAmount
	scrollPosted bool

	// motion the module has not seen yet, see Engine.postMotion
	motion atomic.Pointer[module.Mouse]
}

func newRunner(eng *Engine, side Side, idx int, inst *config.Instance) *runner {
	r := &runner{
		eng:     eng,
		mailbox: make(chan func(), mailboxCap),
		done:    make(chan struct{}),
	}
	r.moveTo(side, idx)
	r.inst.Store(inst)
	return r
}

func (r *runner) moveTo(side Side, idx int) { r.pos.Store(uint64(side)<<32 | uint64(uint32(idx))) }

func (r *runner) slot() SlotRef {
	p := r.pos.Load()
	return SlotRef{Side(p >> 32), int(uint32(p))}
}

// in returns the runner's current instance configuration.
func (r *runner) in() *config.Instance { return r.inst.Load() }

type pendingConfig struct {
	inst     *config.Instance
	onConfig bool
}

// applyConfig schedules a config swap onto the runner goroutine. Never
// blocks: reload must not deadlock against a full mailbox.
func (r *runner) applyConfig(inst *config.Instance, onConfig bool) {
	r.pending.Store(&pendingConfig{inst: inst, onConfig: onConfig})
	r.postNudge()
}

// applyPending performs a scheduled config swap. Runner goroutine only.
func (r *runner) applyPending() {
	p := r.pending.Swap(nil)
	if p == nil {
		return
	}
	r.inst.Store(p.inst)
	clear(r.fxWarned)
	if r.broken.Load() {
		return
	}
	opts, err := p.inst.Table.ResolveOptions(r.active)
	if err != nil {
		r.fail(err.Error())
		return
	}
	r.ctx.SetOptions(opts)
	if !p.onConfig {
		return
	}
	if r.hooks.Config != nil {
		if err := r.hooks.Config(r.ctx); err != nil {
			r.eng.log.Error().Str("module", p.inst.Name).Msgf("OnConfig: %v; restarting", err)
			r.eng.requestRestart(r)
		}
	}
}

func (r *runner) start() {
	if r.in().Err != nil {
		r.park(r.in().Err.Error())
		return
	}

	if r.eng.factory != nil {
		r.mod = r.eng.factory(r.in())
	} else {
		r.mod = r.in().Def.New()
	}
	opts, err := r.in().Table.ResolveOptions(nil)
	if err != nil {
		r.park(err.Error())
		return
	}
	r.hooks = r.mod.Hooks()
	r.ctx = module.NewCtxCore(hostFor(r), opts)

	r.subsMu.Lock()
	r.open = true
	r.subsMu.Unlock()

	r.loopWG.Add(1)
	go r.loop()

	r.post(func() {
		if err := r.mod.Init(r.ctx); err != nil {
			r.fail(fmt.Sprintf("init: %v", err))
		}
	})
}

func (r *runner) loop() {
	defer r.loopWG.Done()
	for {
		select {
		case <-r.done:
			return
		default:
		}
		select {
		case <-r.done:
			return
		case fn := <-r.mailbox:
			r.exec(r.applyPending)
			r.exec(fn)
			r.settle()
			r.render()
		}
	}
}

// post enqueues work for the runner goroutine. It drops the item when the
// runner is stopping.
func (r *runner) post(fn func()) {
	select {
	case r.mailbox <- fn:
	case <-r.done:
	}
}

// postNudge schedules a render without blocking; used from the runner's
// own goroutine (Refresh) where a blocking post could deadlock.
func (r *runner) postNudge() {
	select {
	case r.mailbox <- func() {}:
	default:
	}
}

func (r *runner) exec(fn func()) {
	defer func() {
		if p := recover(); p != nil {
			r.eng.log.Error().Str("module", r.in().Name).Str("stack", string(debug.Stack())).Msgf("panic: %v", p)
			now := time.Now()
			if !r.lastPanic.IsZero() && now.Sub(r.lastPanic) < panicParkTime {
				r.fail(fmt.Sprintf("repeated panic: %v", p))
			}
			r.lastPanic = now
		}
	}()
	fn()
}

// park puts a never-started slot straight into chip mode: the loop never
// runs, done is closed so posts fall through instead of filling the
// mailbox.
func (r *runner) park(msg string) {
	r.broken.Store(true)
	r.brokenMsg = msg
	// Publish before closing done: push gives up on stopped runners.
	r.publish(r.chipSegments())
	r.closeDone()
}

// fail parks the module and shows its error chip. Runner goroutine only.
func (r *runner) fail(msg string) {
	r.broken.Store(true)
	r.brokenMsg = msg
	r.eng.log.Error().Str("module", r.in().Name).Msg(msg)
}

// settle applies pending state changes: re-resolve options, notify the
// module, repeat if the module flipped more states in response.
func (r *runner) settle() {
	for range settleLimit {
		if !r.statesDirty || r.broken.Load() {
			return
		}
		r.statesDirty = false
		opts, err := r.in().Table.ResolveOptions(r.active)
		if err != nil {
			r.fail(err.Error())
			return
		}
		r.ctx.SetOptions(opts)
		if r.hooks.State != nil {
			r.hooks.State(r.ctx)
		}
	}
	r.eng.log.Warn().Str("module", r.in().Name).Msg("state churn: OnState kept flipping states, giving up")
}

func (r *runner) block(t *config.Table, states []string, data module.P) module.Block {
	on, err := t.WhenStates(states, data)
	if err != nil {
		r.warnEffect("when\x00"+err.Error(), "%v", err)
	}
	if len(on) > 0 {
		states = append(slices.Clone(states), on...)
	}
	return t.ResolveBlock(states)
}

func (r *runner) render() {
	if r.broken.Load() {
		r.publish(r.chipSegments())
		return
	}
	seenCfgFx := map[string]bool{}
	t := r.in().Table
	it := t.Item()
	// an item module's own box: its states reach all of it, hover with the
	// pointer anywhere on it
	var box module.Block
	if it != nil {
		box = r.block(t, r.active, nil)
	}
	resolve := func(extra []string, region string, data module.P) module.Resolved {
		states := r.segmentStates(region)
		if len(extra) > 0 {
			states = append(slices.Clone(states), extra...)
		}
		wt := t
		if it != nil {
			wt = it
		}
		b := r.block(wt, states, data)
		if it != nil {
			b = b.Over(box.ForItems())
		}
		return r.resolved(b, seenCfgFx)
	}
	w := module.NewWriterCore(resolve)
	if it != nil {
		rb := r.resolved(box, seenCfgFx)
		var fx []module.Applied
		if rb.ApplyEffects != nil {
			fx = rb.ApplyEffects(nil, nil)
		}
		w.SetFrame(rb, fx)
	}
	if j := r.in().Items; !j.Empty() {
		base := box
		if it == nil {
			base = t.ResolveBlock(r.active)
		}
		j.GapStyle.Background = base.Style().Background
		w.SetGap([]module.Segment{{Content: j, Shape: base.Shape()}})
	}
	r.mod.Render(w)
	r.finishRender(w, seenCfgFx)
}

// resolved turns a block into what the writer styles with.
func (r *runner) resolved(b module.Block, seenCfgFx map[string]bool) module.Resolved {
	var maps map[string]map[string]any
	if r.in().Table.UsesMaps() || r.in().Table.Item().UsesMaps() {
		maps = b.Maps.Env()
	}
	var applyFx func([]module.Applied, module.P) []module.Applied
	if b.Effects != nil {
		fx := b.Effects
		applyFx = func(segFx []module.Applied, data module.P) []module.Applied {
			return r.applyBlockEffects(fx, segFx, data, seenCfgFx)
		}
	}
	var ts vaxis.TextSize
	if b.TextSize != nil {
		ts = b.TextSize.Go()
	}
	var va module.VAlign
	if b.VAlign != nil {
		va = *b.VAlign
	}
	fnt := b.Font
	if fnt == nil {
		fnt = r.eng.DefaultFont()
	}
	return module.Resolved{
		Style:        b.Style(),
		Shape:        b.Shape(),
		Padding:      b.Pad(),
		Formatter:    b.Formatter(),
		ApplyEffects: applyFx,
		Glow:         b.Effects.GlowSpec(),
		Tooltip:      b.Tooltip,
		Vars:         r.eng.Vars(),
		Maps:         maps,
		TextSize:     ts,
		VAlign:       va,
		Font:         fnt,
	}
}

// finishRender publishes what w collected.
func (r *runner) finishRender(w *module.WriterCore, seenCfgFx map[string]bool) {
	r.prevCfgFx = seenCfgFx
	if err := w.Err(); err != nil {
		// a broken brace fails every frame; say it once per config
		for _, line := range strings.Split(err.Error(), "\n") {
			key := "render\x00" + line
			if r.fxWarned[key] || len(r.fxWarned) >= maxWarned {
				continue
			}
			if r.fxWarned == nil {
				r.fxWarned = map[string]bool{}
			}
			r.fxWarned[key] = true
			r.eng.log.Error().Str("module", r.in().Name).Msgf("render: %s", line)
		}
	}
	levels := w.Levels()
	if len(levels) > 0 {
		r.checkVPad(levels[0])
	}
	r.publish(levels)
}

// checkVPad says once when vertical padding can't do what it reads as:
// text on a one-row bar can't move, and padding that eats every row or
// the whole row height leaves nothing drawn.
func (r *runner) checkVPad(segs []module.Segment) {
	rows := int(r.eng.rows.Load())
	var ch float64
	if r.eng.env.CellSize != nil {
		_, ch = r.eng.env.CellSize()
	}
	padded, hasText, hasImg := false, false, false
	textRows, imgPx := 0, 0.0
	groupRows, groupPx := 0, 0.0
	groupPixels := false
	for _, pad := range r.in().GroupPads {
		groupPixels = groupPixels || pad.Top.Px || pad.Bottom.Px
		groupRows += padRows(pad.Top, ch) + padRows(pad.Bottom, ch)
		groupPx += padPx(pad.Top, ch) + padPx(pad.Bottom, ch)
	}
	for _, s := range segs {
		pads := [4]module.Length{s.PadTop, s.PadBottom, s.BoxTop, s.BoxBottom}
		if groupRows == 0 && pads == ([4]module.Length{}) {
			continue
		}
		padded = true
		n, px := groupRows, groupPx
		pixels := groupPixels
		for _, l := range pads {
			pixels = pixels || l.Px
			n += padRows(l, ch)
			px += padPx(l, ch)
		}
		switch c := s.Content.(type) {
		case module.Image:
			if c.Img != nil {
				hasImg, imgPx = true, max(imgPx, px)
			}
		case module.Text:
			if strings.TrimSpace(c.S) != "" {
				if pixels && r.eng.pixelLayout.Load() && s.TextSize == 0 {
					if ch > 0 && px >= float64(rows)*ch {
						r.warnEffect("vpad\x00pixels", "vertical padding takes the whole height: the text is not drawn")
					}
					continue
				}
				hasText, textRows = true, max(textRows, n)
			}
		}
	}
	if !padded {
		return
	}
	if hasText && rows <= 1 && !hasImg {
		r.warnEffect("vpad\x00text", "vertical padding does nothing here: a one-row bar can't move text, only images")
	}
	if hasText && rows > 1 && rows-textRows <= 0 {
		r.warnEffect("vpad\x00rows", "vertical padding takes all %d rows: the text is not drawn", rows)
	}
	if hasImg && ch > 0 && float64(rows)*ch-imgPx <= 0 {
		r.warnEffect("vpad\x00img", "vertical padding takes the whole height: the image is not drawn")
	}
}

func padPx(l module.Length, ch float64) float64 {
	if l.Px {
		return float64(max(l.Value, 0))
	}
	return float64(max(l.Value, 0)) * ch
}

func padRows(l module.Length, ch float64) int {
	if !l.Px {
		return max(l.Value, 0)
	}
	if l.Value <= 0 || ch <= 0 {
		return min(max(l.Value, 0), 1)
	}
	return int(math.Ceil(float64(l.Value) / ch))
}

// cap on remembered warnings, in case messages carry changing values
const maxWarned = 256

func (r *runner) warnEffect(key, format string, args ...any) {
	if r.fxWarned[key] {
		return
	}
	if r.fxWarned == nil {
		r.fxWarned = map[string]bool{}
	}
	r.fxWarned[key] = true
	r.eng.log.Warn().Str("module", r.in().Name).Msgf(format, args...)
}

func (r *runner) cfgEffect(name string, seen map[string]bool) *effects.Instance {
	set := r.eng.effects.Load()
	if set == nil {
		return nil
	}
	seen[name] = true
	if r.cfgFx == nil || r.cfgFx.Set() != set {
		r.cfgFx = effects.NewInstances(set)
	}
	ce, made, ok := r.cfgFx.Get("", name)
	if !ok {
		if !set.Missing(name) {
			r.warnEffect("unknown:"+name, "effects: unknown effect %q", name)
		}
		return nil
	}
	if !made && ce.Params.Decl().Trigger > 0 && !r.prevCfgFx[name] {
		ce.Start = time.Now()
	}
	return ce
}

func (r *runner) applyBlockEffects(fx *module.Effects, segFx []module.Applied, data module.P, seen map[string]bool) []module.Applied {
	if fx == nil || r.eng.effects.Load() == nil {
		return segFx
	}
	out := make([]module.Applied, 0, len(segFx)+len(fx.Order))
	handled := make(map[string]bool, len(segFx))
	if !fx.Clear {
		for _, a := range segFx {
			name := a.Params().Name()
			if spec, ok := fx.Items[name]; ok {
				handled[name] = true
				if spec.Off {
					continue
				}
				if len(spec.Params) > 0 {
					snap := a.Params().Snapshot()
					for k, v := range spec.Params {
						if err := v.ApplyWithData(snap, k, data); err != nil {
							r.warnEffect(name+"."+k, "effects: %s.%s: %v", name, k, err)
						}
					}
					a = module.ApplyParams(snap, a.Start())
				}
			}
			out = append(out, a)
		}
	}
	for _, name := range fx.Order {
		if name == "glow" || handled[name] {
			continue
		}
		spec := fx.Items[name]
		if spec.Off {
			continue
		}
		ce := r.cfgEffect(name, seen)
		if ce == nil {
			continue
		}
		// apply writable state fields to persistent owner params before snapshot so
		// sequence counters advance monotonically for target easing
		for k, v := range spec.Params {
			if module.IsStateParam(ce.Params, k) {
				if err := v.ApplyWithData(ce.Params, k, data); err != nil {
					r.warnEffect(name+"."+k, "effects: %s.%s: %v", name, k, err)
				}
			}
		}
		snap := ce.Params.Snapshot()
		for k, v := range spec.Params {
			if module.IsStateParam(ce.Params, k) {
				continue
			}
			if err := v.ApplyWithData(snap, k, data); err != nil {
				r.warnEffect(name+"."+k, "effects: %s.%s: %v", name, k, err)
			}
		}
		out = append(out, module.ApplyParams(snap, ce.Start))
	}
	return out
}

func (r *runner) publish(segs [][]module.Segment) {
	r.segsMu.Lock()
	same := slices.EqualFunc(r.lastSegs, segs, sameSegments)
	if !same {
		r.lastSegs = segs
	}
	r.segsMu.Unlock()
	if !same {
		at := r.slot()
		r.eng.push(r, Update{Side: at.Side, Index: at.Index, Levels: segs})
	}
}

// sameSegments reports whether two rendered levels would draw identically.
// Segment holds an interface now, so slices.Equal is out: comparing two
// interface values panics outright when the dynamic type is uncomparable.
func sameSegments(a, b []module.Segment) bool {
	return slices.EqualFunc(a, b, module.Segment.Equal)
}

func (r *runner) chipSegments() [][]module.Segment {
	return [][]module.Segment{{module.ChipSegment(r.in().Name)}}
}

// setState flips a state; runner goroutine only.
// segmentStates is the active set as one segment sees it: a segment tagged
// with a region only gets hover and pressed while it is the item under the
// pointer, so hovering workspace 4 doesn't light up 5
func (r *runner) segmentStates(region string) []string {
	if region == "" {
		return r.active
	}
	drop := func(s string) bool {
		return s == config.HoverState && region != r.hoverRegion ||
			s == config.PressedState && region != r.pressRegion
	}
	if !slices.ContainsFunc(r.active, drop) {
		return r.active
	}
	return slices.DeleteFunc(slices.Clone(r.active), drop)
}

func (r *runner) setState(name string, on bool) {
	if r.in().Table == nil || !r.in().Table.Known(name) {
		r.eng.log.Warn().Str("module", r.in().Name).Msgf("unknown state %q", name)
		return
	}
	i := slices.Index(r.active, name)
	if on == (i >= 0) {
		return
	}
	if on {
		r.active = append(r.active, name)
	} else {
		r.active = slices.Delete(r.active, i, i+1)
	}
	r.statesDirty = true
}

// stop tears the module down: sources first, then the Stop hook.
func (r *runner) stop() {
	r.subsMu.Lock()
	r.open = false
	subs := slices.Clone(r.subs)
	r.subs = nil
	r.subsMu.Unlock()

	r.closeDone()
	for _, s := range subs {
		s.Close()
	}

	if r.mod == nil {
		return
	}

	loopDone := make(chan struct{})
	go func() { r.loopWG.Wait(); close(loopDone) }()
	select {
	case <-loopDone:
	case <-time.After(stopTimeout):
		// The Stop hook runs anyway. It is where a module hands back its
		// shared services, and skipping it leaks the refcount for the life
		// of the process: a wedged tray would hold the sni service, and
		// its dbus names, forever. The hook is already isolated in its own
		// goroutine behind a recover and a deadline, and a goroutine that
		// would not settle has broken the serial contract regardless.
		r.eng.log.Warn().Str("module", r.in().Name).Msgf("stop: goroutine did not settle in %v, releasing anyway", stopTimeout)
	}

	if r.ctx != nil {
		fin := make(chan struct{})
		go func() {
			defer close(fin)
			defer func() {
				if p := recover(); p != nil {
					r.eng.log.Error().Str("module", r.in().Name).Str("stack", string(debug.Stack())).Msgf("Stop panic: %v", p)
				}
			}()
			// services taken with Use release after Stop, even if it panics
			defer r.ctx.Teardown()
			if r.hooks.Stop != nil {
				r.hooks.Stop(r.ctx)
			}
		}()
		select {
		case <-fin:
		case <-time.After(stopTimeout):
			r.eng.log.Warn().Str("module", r.in().Name).Msg("Stop hook timed out")
		}
	}
}

func (r *runner) closeDone() {
	r.doneOnce.Do(func() { close(r.done) })
}

// wake forwards resume-from-suspend to every subscription and schedules a
// re-render.
func (r *runner) wake() {
	r.subsMu.Lock()
	subs := slices.Clone(r.subs)
	r.subsMu.Unlock()
	for _, s := range subs {
		s.Wake()
	}
	r.post(func() {})
}

// host adapts runner to module.Host. Methods are only legal on the runner
// goroutine (they are called from module hooks, which the runner runs).
type host struct{ r *runner }

func hostFor(r *runner) module.Host { return host{r} }

func (h host) Name() string { return h.r.in().Name }

func (h host) Logf(format string, args ...any) {
	h.r.eng.log.Info().Str("module", h.r.in().Name).Msgf(format, args...)
}

func (h host) SetState(name string, on bool) { h.r.setState(name, on) }

func (h host) States() []string { return slices.Clone(h.r.active) }

func (h host) Block() module.Block { return h.r.in().Table.ResolveBlock(h.r.active) }

func (h host) EntryKey() string { return h.r.in().Entry }

func (h host) BaseOptions() any {
	o, err := h.r.in().Table.ResolveOptions(nil)
	if err != nil {
		return nil
	}
	return o
}

func (h host) Refresh() { h.r.postNudge() }

func (h host) EffectSet() *effects.Set { return h.r.eng.effects.Load() }

// Fail is for module mistakes the SDK catches, like an effect parameter
// that does not exist. Runner goroutine only, as every module call is.
func (h host) Fail(msg string) { h.r.fail(msg) }

func (h host) Go(fn func()) {
	go func() {
		defer func() {
			if p := recover(); p != nil {
				h.r.eng.log.Error().Str("module", h.r.in().Name).Str("stack", string(debug.Stack())).Msgf("goroutine panic: %v", p)
			}
		}()
		fn()
	}()
}

func (h host) Menus() menu.Menus {
	if h.r.eng.env.Menus == nil {
		return noMenus{}
	}
	return h.r.eng.env.Menus(h.r, h.Go)
}

func (h host) Monitor() module.Monitor {
	if h.r.eng.env.Monitor == nil {
		return module.Monitor{}
	}
	return h.r.eng.env.Monitor()
}

func (h host) IconBox(span int, region string) int {
	if h.r.eng.env.IconBox == nil {
		return 0
	}
	r := h.r
	t := r.in().Table
	pads := []module.Box{r.block(t, r.active, nil).Pad()}
	if it := t.Item(); it != nil {
		pads = append(pads, r.block(it, r.segmentStates(region), nil).Pad())
	}
	return r.eng.env.IconBox(span, int(r.eng.rows.Load()), append(pads, r.in().GroupPads...)...)
}

func (h host) CellSize() (float64, float64) {
	if h.r.eng.env.CellSize == nil {
		return 0, 0
	}
	return h.r.eng.env.CellSize()
}

func (h host) RGB(c vaxis.Color) (vaxis.Color, bool) {
	if h.r.eng.env.RGB == nil {
		return module.StockRGB(c), true
	}
	return h.r.eng.env.RGB(c)
}

// noMenus is a bar without menus, as in tests and previews.
type noMenus struct{}

var errNoMenus = errors.New("this bar has no menus")

func (noMenus) Open(menu.Anchor, menu.Spec) error      { return errNoMenus }
func (noMenus) OpenList(menu.Anchor, *menu.List) error { return errNoMenus }
func (noMenus) OpenListH(menu.Anchor, *menu.List) (menu.ListHandle, error) {
	return nil, errNoMenus
}

func (h host) SubscriptionAdded(s *module.Subscription) {
	r := h.r
	r.subsMu.Lock()
	if !r.open {
		r.subsMu.Unlock()
		return
	}
	r.subs = append(r.subs, s)
	r.subsMu.Unlock()

	err := s.Open(func(v any) {
		r.post(func() { s.Deliver(v) })
	})
	if err != nil {
		r.eng.log.Error().Str("module", r.in().Name).Msgf("source: %v", err)
	}
}
