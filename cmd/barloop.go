// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/core"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/glow"
	"github.com/nekorg/pawbar/internal/icon"
	"github.com/nekorg/pawbar/internal/lookup/colors"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/nekorg/pawbar/internal/preview"
	"github.com/nekorg/pawbar/internal/textrun"
	"github.com/nekorg/pawbar/internal/tui"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/nekorg/pawbar/pkg/module"
	"github.com/rs/zerolog"
	"go.rockorager.dev/vaxis"
)

// hitState is what one pointer motion resolved to.
type hitState struct {
	hit   tui.Hit
	ok    bool
	group int
}

// deadline is a timer that exists only while something waits on it.
type deadline struct {
	t *time.Timer
	c <-chan time.Time
}

func (d *deadline) arm(at time.Time, ok bool) {
	if !ok {
		d.stop()
		return
	}
	dur := max(time.Until(at), time.Millisecond)
	if d.t == nil {
		d.t = time.NewTimer(dur)
		d.c = d.t.C
		return
	}
	d.t.Reset(dur)
}

func (d *deadline) stop() {
	if d.t != nil {
		d.t.Stop()
	}
	d.t, d.c = nil, nil
}

// frameClock ticks only while something on the bar moves: the glow fading or
// sliding, an Animated effect kitty cannot run alone, a Trigger effect's run.
type frameClock struct {
	moving bool
	t      *time.Ticker
	c      <-chan time.Time
}

func (f *frameClock) startIfMoving() {
	if f.moving && f.t == nil {
		f.t = time.NewTicker(16 * time.Millisecond)
		f.c = f.t.C
	}
}

func (f *frameClock) stopIfIdle() {
	if !f.moving && f.t != nil {
		f.t.Stop()
		f.t, f.c = nil, nil
	}
}

// barEffects is the shader side of a bar: the loaded set and everything
// built from it.
type barEffects struct {
	set     *effects.Set
	dir     string
	painter *effects.Painter

	// the glow follows the clickable slot under the pointer
	glowOn       bool
	glowFx       effects.Params
	lastGlowSpec *module.EffectSpec
	anim         glow.Anim

	revFx effects.Params
	revOn bool

	// bar and group effects, keyed by group id, "" for the bar
	static *effects.Instances

	backdropSynced bool
	backdropOn     bool

	// kitty is redrawing every refresh, see syncTick
	tickOn bool
}

// use switches to set, loaded from dir. set may be nil: no effects.
func (e *barEffects) use(vx *vaxis.Vaxis, set *effects.Set, dir string, reveal config.RevealEffectConfig, log zerolog.Logger) {
	e.set, e.dir = set, dir
	e.painter = effects.NewPainter(vx, set)
	e.glowOn = set != nil && set.Has("glow")
	e.glowFx, _ = set.New("glow")
	e.revFx, e.revOn = loadRevealEffect(set, reveal, log)
	e.resetCaches()
}

// resetCaches drops per-effect state, for a config or pipeline change.
func (e *barEffects) resetCaches() {
	e.static = effects.NewInstances(e.set)
	e.backdropSynced = false
	// a newly loaded pipeline starts with the tick off
	e.tickOn = false
}

// evalStatic resolves specSet against the loaded effects, keeping each
// instance's start time and state params across frames under key.
func (e *barEffects) evalStatic(key string, specSet *module.Effects) []effects.Instance {
	if e.set == nil || specSet == nil {
		return nil
	}
	out := make([]effects.Instance, 0, len(specSet.Order))
	for _, name := range specSet.Order {
		if name == "glow" {
			continue
		}
		spec := specSet.Items[name]
		if spec.Off {
			continue
		}
		inst, _, ok := e.static.Get(key, name)
		if !ok {
			continue
		}
		for k, v := range spec.Params {
			if module.IsStateParam(inst.Params, k) {
				_ = v.Apply(inst.Params, k)
			}
		}
		snap := inst.Params.Snapshot()
		for k, v := range spec.Params {
			if module.IsStateParam(inst.Params, k) {
				continue
			}
			_ = v.Apply(snap, k)
		}
		out = append(out, effects.Instance{Params: snap, Start: inst.Start})
	}
	return out
}

// barLoop is one run of a bar: what its loop owns, touched only from the
// loop's goroutine.
type barLoop struct {
	b      *bar
	log    zerolog.Logger
	cfg    *config.Bar
	vx     *vaxis.Vaxis
	win    vaxis.Window
	w      int
	shaper *textrun.Shaper
	engine *core.Engine
	lay    *tui.Layout
	events chan vaxis.Event

	// effects resolve @names against the theme on every render, so a reload
	// that swaps it reaches them
	themeVars   atomic.Pointer[map[string]string]
	iconGeom    atomic.Pointer[iconGeom]
	lastVertPad float64
	// margin is what the panel's margins are set to now, in logical px
	margin [4]int

	// pending is the one event pulled off the queue while collapsing a
	// burst of pointer motion. It is handled on the next turn, so ordering
	// holds.
	pending     vaxis.Event
	lastHit     hitState
	haveLastHit bool
	mouseShape  vaxis.MouseShape

	fx         barEffects
	revAnim    revealAnim
	ptr        pointerState
	springs    springPool
	drawers    drawerCtrl
	tooltips   tooltipCtrl
	lastUpdate time.Time
	updateAt   deadline
	drawerAt   deadline
	tipAt      deadline
	hoverAt    deadline
	frames     frameClock

	clicks  clicks
	clickAt deadline
	scrolls scrolls
	// detailed is kitty's answer about detailed mouse reports: 0 until
	// it comes, then 1 or -1
	detailed int8

	ctl barControl
}

// barControl is the preview harness's side of the loop.
type barControl struct {
	srv         *preview.ControlServer
	readyRep    chan preview.ControlResp
	waitRep     chan preview.ControlResp
	wait        deadline
	updatesSeen int
}

// run drives the bar until it is stopped, its panel goes away, or it asks to
// exit. A panic is the caller's to recover.
func (b *bar) run() int {
	log := b.log
	cfg, compileIssues := config.Compile(b.cfg.For(b.output))
	issues := append(slices.Clone(b.cfgIssues), compileIssues...)
	for _, issue := range compileIssues {
		log.Warn().Msgf("config: %s", issue.Error())
	}
	if (cfg.Settings.Strict || b.app.strict) && len(issues) > 0 {
		log.Error().Msgf("config: strict mode, refusing to start with %d issue(s)", len(issues))
		return 1
	}

	vx, err := vaxis.New(vaxis.Options{
		WithTTY:         b.p.TTYName(),
		NoSignals:       true,
		EnableSGRPixels: true,
		// click counts and fractional scrolling; asked for even with
		// KittyOnly, a kitty before 1.0 does not have it
		EnableDetailedMouse: true,
		// pawbar opens this panel itself, so there is nothing to detect.
		KittyOnly: true,
		// the bar's panel is FocusNotAllowed and handles one key, Ctrl+c,
		// which arrives as a plain C0 either way. Menu hosts do need the
		// protocol; see pkg/menus.
		DisableKittyKeyboard: true,
	})
	if err != nil {
		log.Error().Msgf("initializing vaxis: %v", err)
		return 1
	}
	defer vx.Close()

	l := &barLoop{b: b, log: log, cfg: cfg, vx: vx, mouseShape: vaxis.MouseShapeDefault, tooltips: tooltipCtrl{m: b.menus}}
	l.themeVars.Store(&cfg.Vars)
	b.menus.SetTheme(compileMenuTheme(cfg.Menus, cfg.Vars))
	b.menus.SetSwitchOnHover(cfg.Settings.Menus.SwitchOnHover)
	b.menus.SetAlign(cfg.Settings.Menus.Align.Click, cfg.Settings.Menus.Align.Hover)
	b.menus.SetMargin(cfg.Settings.Menus.Margin.Menu, cfg.Settings.Menus.Margin.Tooltip)
	l.margin = marginPx(cfg.Settings.Layout.Margin, 0, 0)

	// set only once the pipeline is loaded into the instance
	set, dir := l.loadEffects(b.shaderDir)
	l.fx.use(vx, set, dir, cfg.Settings.FullscreenReveal.Val.Effect, log)
	applyBarSurface(b.p, cfg.Settings, set.HasBg())

	l.win = vx.Window()
	l.win.Clear()
	size := vx.Size()
	b.menus.SetCellMetrics(size.Cols, size.Rows, size.XPixel, size.YPixel)
	applyBarSpacing(b.p, b.mon.Scale(), cfg.Settings, size, &l.lastVertPad)
	l.shaper = textrun.New(l.shaperOptions())
	setTextCell(l.shaper, size)

	l.syncIconGeom()
	l.syncMargin()
	l.engine = core.New(cfg, log, core.Env{Menus: b.menus.For, MenuUp: b.menus.Up, PointerOn: b.menus.PointerOn, Box: l.slotBox, Monitor: b.mon.Module, IconBox: l.iconBox, CellSize: l.cellSize})
	l.engine.SetEffects(set)
	if b.app.fixture != "" {
		f, err := preview.LoadFixture(b.app.fixture)
		if err != nil {
			log.Error().Msgf("preview fixture: %v", err)
			return 1
		}
		l.engine.SetModuleFactory(preview.ModuleFactory(f))
	}
	l.ctl.srv, err = preview.ListenControl(b.app.control)
	if err != nil {
		log.Error().Msgf("preview control: %v", err)
		return 1
	}
	defer l.ctl.srv.Close()

	w, h := l.win.Size()
	l.w = w
	log.Debug().Msgf("panel size (cells): %d, %d", w, h)
	l.lay = tui.New(vx, l.shaper, l.w, cfg.Settings, cfg.Join)
	l.lay.SetScale(b.mon.Scale)
	l.syncLayout()

	configureMotion(&l.ptr, &l.springs, cfg.Settings.Motion)
	l.configureInput(cfg.Settings)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.events = vx.Events()
	userSignals := setupUserSignals()
	resumeCh := watchResume(ctx)

	l.engine.Start()
	defer l.engine.Stop()
	l.render()
	return l.loop(userSignals, resumeCh)
}

func (l *barLoop) shaperOptions() textrun.Options {
	s := l.cfg.Settings
	vx := l.vx
	return textrun.Options{
		KittyCmd:      s.Kitty.Command,
		KittyConfig:   s.Kitty.ConfigFile(),
		FontSize:      menus.PanelFontSize,
		Family:        kittyFontFamily(s.Font),
		BaselineNudge: s.Text.BaselineNudge,
		// The shaper comes up in the background, so this fires off the
		// loop's goroutine. It only asks for a repaint; the Redraw handler
		// drops the cached cells, on the loop, where touching the layout is
		// safe.
		Notify: func() { vx.PostEvent(vaxis.Redraw{}) },
	}
}

// iconGeom is what module IconBox reads, swapped whole so runner goroutines
// never see a torn cell size.
type iconGeom struct {
	cellW, cellH int
	scale        float64
}

// syncIconGeom stores the current cell size and scale, reporting whether
// they changed.
func (l *barLoop) syncIconGeom() bool {
	size := l.vx.Size()
	g := iconGeom{scale: l.b.mon.Scale()}
	if size.Cols > 0 && size.Rows > 0 {
		g.cellW, g.cellH = size.XPixel/size.Cols, size.YPixel/size.Rows
	}
	if old := l.iconGeom.Load(); old != nil && *old == g {
		return false
	}
	l.iconGeom.Store(&g)
	return true
}

func (l *barLoop) iconBox(span, rows int, pads ...module.Box) int {
	g := l.iconGeom.Load()
	if g == nil {
		return 0
	}
	return tui.IconBox(span, rows, g.cellW, g.cellH, g.scale, pads...)
}

func (l *barLoop) cellSize() (w, h float64) {
	g := l.iconGeom.Load()
	if g == nil || g.scale <= 0 {
		return 0, 0
	}
	return float64(g.cellW) / g.scale, float64(g.cellH) / g.scale
}

// syncMargin sets the panel's margins from the config once the cell size
// can turn cell sides into px, and tells the menus where the bar sits.
func (l *barLoop) syncMargin() {
	s := l.cfg.Settings
	cw, ch := l.cellSize()
	m := marginPx(s.Layout.Margin, cw, ch)
	if m != l.margin {
		_ = l.b.p.Configure(katnip.WithMargins(m[0], m[1], m[2], m[3]))
		l.margin = m
	}
	l.b.menus.SetBarGeometry(s.Layout.Edge, m[0], m[2], m[3], m[1], barThicknessPx(s))
}

// syncLayout hands the layout the engine's slot tables.
func (l *barLoop) syncLayout() {
	l.lay.SetSlotCounts(l.engine.SlotCounts())
	l.lay.SetJoinSlots(l.engine.JoinSlots())
	l.lay.SetSlotPriorities(l.engine.SlotPriorities())
	l.lay.SetGroups(l.cfg.Groups, l.engine.SlotGroups())
}

// loadEffects loads the pipeline in dir and turns it on for the panel. It
// returns no set when there is none or it would not load.
func (l *barLoop) loadEffects(dir string) (*effects.Set, string) {
	if dir == "" {
		return nil, ""
	}
	set, err := effects.Load(dir)
	if err == nil {
		err = l.b.p.Event(effects.Event)
	}
	if err != nil {
		l.log.Warn().Msgf("shaders: %v", err)
		return nil, ""
	}
	l.bindTheme(set)
	return set, dir
}

func (l *barLoop) bindTheme(set *effects.Set) {
	if set == nil {
		return
	}
	set.Theme = func(name string) (r, g, b float64, ok bool) {
		v, ok := (*l.themeVars.Load())[name]
		if !ok {
			return 0, 0, 0, false
		}
		c, err := colors.ParseColor(v)
		if rgb := c.Params(); err == nil && len(rgb) == 3 {
			return float64(rgb[0]) / 255, float64(rgb[1]) / 255, float64(rgb[2]) / 255, true
		}
		return 0, 0, 0, false
	}
}

func (l *barLoop) setLayer(layer string) {
	if err := l.b.setLayer(l.vx, layer); err != nil {
		l.log.Debug().Msgf("reveal: layer=%s: %v", layer, err)
	}
}

func (l *barLoop) cellWidthPx() int {
	sz := l.vx.Size()
	if sz.Cols <= 0 || sz.XPixel <= 0 {
		return 0
	}
	return max(sz.XPixel/sz.Cols, 1)
}

// slotBox is where a module, or one item of it, is on the bar.
func (l *barLoop) slotBox(side core.Side, idx int, region string) image.Rectangle {
	if l.lay == nil {
		return image.Rectangle{}
	}
	ch := 0
	if sz := l.vx.Size(); sz.Rows > 0 {
		ch = sz.YPixel / sz.Rows
	}
	return l.lay.BoxPx(tui.Hit{Side: int(side), Index: idx, Region: region}, l.cellWidthPx(), ch)
}

func (l *barLoop) render() {
	if l.revAnim.SuppressRender() {
		return
	}
	l.lay.Render(l.win)
	if l.placeEffects() {
		return
	}
	l.vx.Render()
	if l.vx.Size().XPixel > 0 {
		l.revAnim.MarkOccludedDrawn()
	}
}

// fullResize repaints every cell instead of diffing. It is also the way back
// from a desync: if the terminal ever disagreed with the model about where a
// grapheme ended, only a full repaint clears the stale columns.
func (l *barLoop) fullResize() {
	l.revAnim.InvalidateOccluded()
	l.win = l.vx.Window()
	l.w, _ = l.win.Size()
	l.lay.Resize(l.w)
	l.lay.Render(l.win)
	if l.placeEffects() {
		return
	}
	l.vx.Refresh()
	if l.vx.Size().XPixel > 0 {
		l.revAnim.MarkOccludedDrawn()
	}
}

// placeEffects writes the strip for the cells just laid out: module effects
// in bar order, the glow on top. Called on every frame, so an effect follows
// its module when it changes width. Returns true when the caller should skip
// vx.Render (the committed alpha=0 buffer is already live).
func (l *barLoop) placeEffects() bool {
	fx := &l.fx
	if fx.set == nil {
		return false
	}
	ptr, springs, lay, cfg := &l.ptr, &l.springs, l.lay, l.cfg
	now := time.Now()
	step := l.revAnim.Step(now)
	if step.setLayer != "" {
		l.setLayer(step.setLayer)
	}
	if step.skipRender {
		l.frames.moving = false
		l.syncTick(false)
		return true
	}
	sz := l.vx.Size()
	cw := 0
	if sz.Cols > 0 {
		cw = sz.XPixel / sz.Cols
	}
	var entries []effects.Entry
	moving := ptr.step(now)
	anim := false
	unitClip := map[unitKey]uint32{}
	nextClip := uint32(1)
	clipFor := func(k unitKey) uint32 {
		if id, ok := unitClip[k]; ok {
			return id
		}
		id := nextClip
		nextClip++
		unitClip[k] = id
		return id
	}
	hasBgEntry := false
	var barMaskClip uint32
	var barFgEntries []effects.Entry
	if cfg.Settings.Effects != nil && sz.XPixel > 0 {
		bClip := clipFor(barUnitKey())
		bhv, bpr := ptr.easeBar()
		for _, inst := range fx.evalStatic("", cfg.Settings.Effects) {
			d := inst.Params.Decl()
			st := d.EffectiveStage()
			bState, bSince := ptr.stateBar(inst.Start, d.Trigger > 0, now)
			if d.Trigger > 0 {
				if inst.Start.IsZero() || bSince >= time.Duration(d.Trigger)*time.Millisecond {
					continue
				}
				moving = true
			}
			moving = moving || fx.set.NeedsFrames(d) || lingering(d, inst.Start, now)
			anim = anim || d.Animated
			ent := effects.Entry{
				X0: 0, X1: sz.XPixel, Y0: 0, Y1: 0,
				State: bState, Hover: bhv, Press: bpr, Eased: true,
				ClipID: bClip, Since: bSince, Triggered: inst.Start, Params: inst.Params,
			}
			if st == effects.StageBg || st == effects.StageBgPost {
				hasBgEntry = true
				if st == effects.StageBg && d.HasMask {
					barMaskClip = bClip
				}
				entries = append(entries, ent)
			} else {
				barFgEntries = append(barFgEntries, ent)
			}
		}
	}

	groupMaskClip := map[int]uint32{}
	for _, gs := range lay.GroupSpans(cw) {
		g := cfg.GroupByID(gs.ID)
		if g == nil || g.Effects == nil {
			continue
		}
		gClip := clipFor(groupKey(gs.ID))
		ghv, gpr := ptr.easeGroup(gs.ID)
		var actRect, hovRect [4]int
		var hasAct, hasHov, rectsComputed bool
		for _, inst := range fx.evalStatic(strconv.Itoa(gs.ID), g.Effects) {
			d := inst.Params.Decl()
			st := d.EffectiveStage()
			if st == effects.StageBg || st == effects.StageBgPost {
				hasBgEntry = true
				if st == effects.StageBg && d.HasMask {
					groupMaskClip[gs.ID] = gClip
				}
			}
			gState, gSince := ptr.stateGroup(gs.ID, inst.Start, d.Trigger > 0, now)
			if d.Trigger > 0 {
				if inst.Start.IsZero() || gSince >= time.Duration(d.Trigger)*time.Millisecond {
					continue
				}
				moving = true
			}
			moving = moving || fx.set.NeedsFrames(d) || lingering(d, inst.Start, now)
			anim = anim || d.Animated
			if d.UsesRects && !rectsComputed {
				rectsComputed = true
				ax0, ax1, okA := lay.GroupActiveSpanPx(gs.ID, cw)
				var mA, mH bool
				actRect, hasAct, mA = springs.step(springKey{groupID: gs.ID}, [4]int{ax0, 0, ax1, 0}, okA, false, now)
				hx0, hx1, okH := lay.GroupHoverSpanPx(gs.ID, ptr.hoverHit, ptr.hovering, cw)
				hovRect, hasHov, mH = springs.step(springKey{groupID: gs.ID, isHover: true}, [4]int{hx0, 0, hx1, 0}, okH, ghv > 0, now)
				moving = moving || mA || mH
			}
			entries = append(entries, effects.Entry{
				X0: gs.X0, X1: gs.X1, PadL: gs.PadL, PadR: gs.PadR,
				State: gState, Hover: ghv, Press: gpr, Eased: true,
				ClipID: gClip, FallbackClipID: barMaskClip,
				HasActive: d.UsesRects && hasAct, ActiveRect: actRect,
				HasHover: d.UsesRects && hasHov, HoverRect: hovRect,
				Since: gSince, Triggered: inst.Start, Params: inst.Params, Content: gs.Content,
			})
		}
	}

	fallbackClipFor := func(gid int) uint32 {
		anc := lay.GroupAncestors(gid)
		for i := len(anc) - 1; i >= 0; i-- {
			if cid, ok := groupMaskClip[anc[i]]; ok {
				return cid
			}
		}
		return barMaskClip
	}

	ch := 0
	if sz.Rows > 0 && sz.YPixel > 0 {
		ch = max(sz.YPixel/sz.Rows, 1)
	}
	padTopPx := int(math.Round(l.lastVertPad / 0.75 * l.b.mon.Scale()))
	for _, r := range lay.EffectRuns() {
		p, start := r.Effect.Params(), r.Effect.Start()
		d := p.Decl()
		st := d.EffectiveStage()
		if st == effects.StageBg || st == effects.StageBgPost {
			hasBgEntry = true
		}
		state, since := ptr.stateFor(r.Hit.Side, r.Hit.Index, r.Hit.Region, start, d.Trigger > 0, now)
		if d.Trigger > 0 {
			if start.IsZero() || since >= time.Duration(d.Trigger)*time.Millisecond {
				continue
			}
			moving = true
		}
		moving = moving || fx.set.NeedsFrames(d) || lingering(d, start, now)
		anim = anim || d.Animated
		x0 := r.C0*cw + r.InsetL
		x1 := r.C1*cw - r.InsetR
		if x1 < x0 {
			x1 = x0
		}
		y0, y1 := 0, 0
		if ch > 0 && (r.R0 > 0 || r.R1 < lay.Rows()) {
			y0 = padTopPx + r.R0*ch
			y1 = padTopPx + r.R1*ch
		}
		hv, pr := ptr.easeFor(r.Hit.Side, r.Hit.Index, r.Hit.Region)
		var actRect, hovRect [4]int
		var hasAct, hasHov bool
		if d.UsesRects {
			// container-spanning module effect (e.g. ws indicator): reflect hover across any region of this slot
			if r.Hit.Region == "" && ptr.hovering && ptr.hoverHit.Side == r.Hit.Side && ptr.hoverHit.Index == r.Hit.Index {
				hv, pr = ptr.easeFor(ptr.hoverHit.Side, ptr.hoverHit.Index, ptr.hoverHit.Region)
				state, since = ptr.stateFor(ptr.hoverHit.Side, ptr.hoverHit.Index, ptr.hoverHit.Region, start, d.Trigger > 0, now)
			}
			ax0, ax1, okA := lay.ActiveSpanPx(r.Hit.Side, r.Hit.Index, cw)
			var mA, mH bool
			actRect, hasAct, mA = springs.step(springKey{side: r.Hit.Side, idx: r.Hit.Index}, [4]int{ax0, 0, ax1, 0}, okA, false, now)
			hx0, hx1, okH := lay.ModuleHoverSpanPx(r.Hit.Side, r.Hit.Index, ptr.hoverHit, ptr.hovering, cw)
			hovRect, hasHov, mH = springs.step(springKey{side: r.Hit.Side, idx: r.Hit.Index, isHover: true}, [4]int{hx0, 0, hx1, 0}, okH, hv > 0, now)
			moving = moving || mA || mH
		}
		entries = append(entries, effects.Entry{
			X0: x0, X1: x1, Y0: y0, Y1: y1, PadL: r.PadL, PadR: r.PadR,
			State: state, Hover: hv, Press: pr, Eased: true,
			ClipID: clipFor(hitKey(r.Hit)), FallbackClipID: fallbackClipFor(r.Hit.Group),
			HasActive: hasAct, ActiveRect: actRect,
			HasHover: hasHov, HoverRect: hovRect,
			Since: since, Triggered: start, Params: p, Content: r.Content,
		})
	}
	entries = append(entries, barFgEntries...)
	_, wantsBgFromSurface := barBgAlpha(cfg.Settings)
	wantBackdrop := fx.set.HasBg() && (hasBgEntry || wantsBgFromSurface)
	if !fx.backdropSynced || wantBackdrop != fx.backdropOn {
		syncBarBackdrop(l.b.p, cfg.Settings, fx.painter, wantBackdrop)
		fx.backdropSynced = true
		fx.backdropOn = wantBackdrop
	}
	if fx.glowOn {
		gx0, gx1, ok := lay.GlowSpanPx(ptr.hoverHit, cw)
		spec := lay.HoverGlow(ptr.hoverHit)
		if ptr.hovering && ok && cw > 0 && l.engine.Interactive(core.Side(ptr.hoverHit.Side), ptr.hoverHit.Index) && (spec == nil || !spec.Off) {
			fx.anim.Show(gx0, gx1, now)
			fx.lastGlowSpec = spec
		} else {
			fx.anim.Hide(now)
		}
		moving = moving || fx.anim.Moving(now)
		if x0, x1, a := fx.anim.At(now); a > 0 {
			p := fx.glowFx.Snapshot()
			scale := 1.0
			if fx.lastGlowSpec != nil {
				for k, v := range fx.lastGlowSpec.Params {
					if k == "amount" && len(v.Nums) == 1 {
						scale = v.Nums[0]
						continue
					}
					_ = v.Apply(p, k)
				}
			}
			_ = p.Set("amount", a*scale)
			gState, gSince := ptr.stateFor(ptr.hoverHit.Side, ptr.hoverHit.Index, ptr.hoverHit.Region, time.Time{}, false, now)
			ghv, gpr := ptr.easeFor(ptr.hoverHit.Side, ptr.hoverHit.Index, ptr.hoverHit.Region)
			entries = append(entries, effects.Entry{
				X0: int(x0 + 0.5), X1: int(x1 + 0.5),
				State: gState | effects.Hover, Hover: ghv, Press: gpr, Eased: true,
				ClipID:         unitClip[hitKey(ptr.hoverHit)],
				FallbackClipID: fallbackClipFor(ptr.hoverHit.Group),
				Since:          gSince, Params: p, Pointer: true,
			})
		}
	}
	if step.active && fx.revOn && sz.XPixel > 0 {
		p := fx.revFx.Snapshot()
		_ = p.Set("progress", step.progress)
		_ = p.Set("origin", step.origin)
		if step.hiding {
			_ = p.Set("hiding", 1)
		} else {
			_ = p.Set("hiding", 0)
		}
		entries = append(entries, effects.Entry{X0: 0, X1: sz.XPixel, Params: p})
		if step.moving {
			moving = true
		}
	}
	if fx.painter.Draw(entries) {
		moving = true
	}
	if l.revAnim.phase == revealHiddenBehindFS {
		// one transparent frame behind fullscreen; do not tick while occluded
		moving = false
		anim = false
	}
	l.frames.moving = moving
	l.frames.startIfMoving()
	l.syncTick(anim)
	return false
}

func lingering(d *effects.Decl, start, now time.Time) bool {
	return d.Linger > 0 && !start.IsZero() && now.Sub(start) < time.Duration(d.Linger)*time.Millisecond
}

// syncTick has kitty redraw every refresh while an [Animated] effect is on
// screen. its strip can stop changing, and then nothing else wakes kitty.
func (l *barLoop) syncTick(on bool) {
	fx := &l.fx
	on = on && fx.set.Ticks() && !effects.Paused()
	if on == fx.tickOn {
		return
	}
	ev := effects.TickOff
	if on {
		ev = effects.TickOn
	}
	// a failed event is not retried, that would be a warning every frame
	fx.tickOn = on
	if err := l.b.p.Event(ev); err != nil {
		l.log.Warn().Msgf("shaders: %v", err)
	}
}

// pointerLeft handles the pointer leaving the bar, by focus or by motion.
func (l *barLoop) pointerLeft() {
	l.b.menus.PointerPresent(false)
	l.engine.PointerLeft()
	l.hoverAt.arm(l.engine.HoverDue())
	now := time.Now()
	l.tooltips.hide()
	l.tipAt.arm(l.tooltips.nextDeadline())
	dChanged := l.drawers.onLeave(l.lay, l.cfg, now)
	l.drawerAt.arm(l.drawers.nextDeadline())
	changed := l.ptr.onLeave(now)
	if dChanged || (l.fx.set != nil && changed && l.mouseShape == vaxis.MouseShapeDefault) {
		l.render()
	}
	updateMouseShape(l.vx, l.render, vaxis.MouseShapeDefault, &l.mouseShape)
	l.haveLastHit = false
}

// screen runs one terminal event and reports whether the bar should exit.
func (l *barLoop) screen(ev vaxis.Event) bool {
	switch ev := ev.(type) {
	case vaxis.Resize:
		// vaxis only tracks the new geometry if we hand the event back;
		// without this Window().Size() and the cell buffers stay at
		// whatever init measured.
		l.vx.Resize(ev)
		l.b.menus.SetCellMetrics(ev.Cols, ev.Rows, ev.XPixel, ev.YPixel)
		setTextCell(l.shaper, l.vx.Size())
		// A resize is how a mode or scale change on this output reaches
		// the bar; the cached geometry is now stale.
		monitor.Invalidate()
		applyBarSpacing(l.b.p, l.b.mon.Scale(), l.cfg.Settings, l.vx.Size(), &l.lastVertPad)
		if l.syncIconGeom() {
			l.engine.Refresh()
		}
		l.syncMargin()
		l.fullResize()
		l.log.Debug().Msgf("panel size: %d, %d", ev.XPixel, ev.YPixel)
	case vaxis.Redraw:
		// Every poster of this is something that changes how a cell
		// rasterises rather than what it says: the shaper coming up, or a
		// colour the terminal finally answered for. The cache is keyed on
		// the snapshot and knows about neither.
		l.lay.Invalidate()
		l.render()
	case vaxis.ColorThemeUpdate:
		// Indexed and default colours are resolved by asking the terminal,
		// and it has just changed its mind.
		icon.ResetTheme()
		l.engine.Refresh()
		l.lay.ForgetColors()
		l.fullResize()
	case vaxis.Key:
		if ev.String() == "Ctrl+c" {
			l.vx.PostEvent(vaxis.QuitEvent{})
		}
	case vaxis.FocusOut:
		l.pointerLeft()
	case vaxis.Mouse:
		l.mouse(ev)
	case vaxis.Scroll:
		l.scroll(ev)
	case vaxis.DetailedMouse:
		l.detailed = -1
		if ev.Supported {
			l.detailed = 1
		}
		l.warnMultiClicks()
	case vaxis.QuitEvent:
		l.log.Info().Msg("received exit signal")
		return true
	}
	return false
}

func (l *barLoop) mouse(ev vaxis.Mouse) {
	if ev.EventType == vaxis.EventLeave {
		l.pointerLeft()
		return
	}
	if ev.EventType == vaxis.EventEnter {
		// arriving somewhere is moving there
		ev.EventType = vaxis.EventMotion
	}
	lay, cfg := l.lay, l.cfg
	if ev.EventType == vaxis.EventMotion {
		ev = newestMotion(ev, l.events, &l.pending)
	}
	if ev.Outside && intoPadBand(l.vx.Size(), l.padPx(), ev.XPixel, &ev.Row, &ev.YPixel) {
		ev.Outside = false
	}
	// The pointer is on this bar, so this is the bar whose menus can be
	// opened next: the warm panels belong on this monitor.
	l.b.menus.PointerPresent(true)
	if ev.EventType == vaxis.EventPress {
		l.tooltips.hide()
		l.tipAt.arm(l.tooltips.nextDeadline())
	}
	if sz := l.vx.Size(); sz.XPixel > 0 {
		l.revAnim.NotePointer(ev.XPixel, sz.XPixel)
	}
	hit, ok, colGroup := lay.HitAtPixel(ev.XPixel, ev.Row, l.cellWidthPx())
	if colGroup == 0 && ok {
		colGroup = hit.Group
	}
	l.engine.PointerAt(ev.XPixel, ev.YPixel)
	// Motion carries nothing else downstream but the slot/group it landed
	// on, except for modules that follow the pointer.
	st := hitState{hit: hit, ok: ok, group: colGroup}
	if ev.EventType == vaxis.EventMotion && l.haveLastHit && st == l.lastHit {
		if ok {
			l.engine.Motion(core.Side(hit.Side), hit.Index, hit.Region, ev)
		}
		return
	}
	prevGroups := lay.GroupAncestors(l.lastHit.group)
	l.lastHit, l.haveLastHit = st, true
	groups := lay.GroupAncestors(colGroup)
	now := time.Now()
	dChanged := l.drawers.onHoverGroups(groups, lay, cfg, now)
	l.drawerAt.arm(l.drawers.nextDeadline())
	l.engine.Mouse(core.Side(hit.Side), hit.Index, hit.Region, ev, ok)
	l.hoverAt.arm(l.engine.HoverDue())
	toggle := func(g *config.Group) func() {
		return func() {
			if lay.SetDrawerOpen(g.ID, !lay.DrawerOpen(g.ID)) {
				dChanged = true
			}
		}
	}
	if ev.EventType == vaxis.EventMotion {
		if ok && l.engine.HoverMenu(core.Side(hit.Side), hit.Index) {
			// the menu goes where the tooltip would
			l.tooltips.hide()
		} else {
			l.tooltips.onHover(ev.XPixel, ev.Row, ev.YPixel, l.cellWidthPx(), lay, cfg, now)
		}
		l.tipAt.arm(l.tooltips.nextDeadline())
		for _, gid := range groups {
			if slices.Contains(prevGroups, gid) {
				continue
			}
			if g := cfg.GroupByID(gid); g != nil && len(g.On["hover"]) > 0 {
				core.RunGroupActions(g.On["hover"], l.log, toggle(g))
			}
		}
	}
	if btn := mouseButtonName(ev); btn != "" && !isScrollName(btn) && (ev.EventType == vaxis.EventPress || ev.EventType == vaxis.EventRelease) {
		t, binds := l.clickTarget(hit, ok, groups, btn)
		var fires []clickFire
		if ev.EventType == vaxis.EventPress {
			if menus.DismissButton(ev.Button) {
				l.b.menus.BarPressed(t != (clickTarget{}))
			}
			count := 0
			if ev.Detailed {
				count = ev.Count
			}
			fires = l.clicks.press(btn, count, t, binds, ev.XPixel, ev.YPixel, now)
		} else {
			// a grabbed release off the bar still names the nearest cell
			if ev.Outside {
				t = clickTarget{}
			}
			fires = l.clicks.release(btn, t, t != (clickTarget{}), now)
		}
		if l.runClicks(fires) {
			dChanged = true
		}
		l.clicksDone()
		l.clickAt.arm(l.clicks.deadline())
	}
	if ev.EventType == vaxis.EventPress {
		if ev.Button == vaxis.MouseLeftButton && l.drawers.onClick(hit, ok, colGroup, lay, cfg) {
			dChanged = true
		}
		// wheel clicks without detailed reports; the rest fire from clicks
		if btn := mouseButtonName(ev); isScrollName(btn) && (!ok || !l.engine.SlotHandlesButton(core.Side(hit.Side), hit.Index, btn)) {
			for i := len(groups) - 1; i >= 0; i-- {
				if g := cfg.GroupByID(groups[i]); g != nil && len(g.On[btn]) > 0 {
					core.RunGroupActions(g.On[btn], l.log, toggle(g))
					break
				}
			}
		}
	}
	shape := vaxis.MouseShapeDefault
	if ok && hit.Shape != "" {
		shape = hit.Shape
	} else if colGroup != 0 {
		shape = lay.GroupCursor(colGroup)
	}
	changed := l.ptr.onMouseWithGroups(ev, hit, ok, groups, now)
	if dChanged || (l.fx.set != nil && changed && shape == l.mouseShape) {
		l.render()
	}
	updateMouseShape(l.vx, l.render, shape, &l.mouseShape)
}

// reload swaps in a new config. A config that does not compile cleanly
// enough is refused and the bar keeps the one it has.
func (l *barLoop) reload(rl barReload) {
	issues := slices.Clone(rl.issues)
	next, ci := config.Compile(rl.f.For(l.b.output))
	issues = append(issues, ci...)
	for _, issue := range ci {
		l.log.Warn().Msgf("config: %s", issue.Error())
	}
	strict := next.Settings.Strict || l.b.app.strict
	if issues.Fatal() || (strict && len(issues) > 0) {
		l.log.Warn().Msg("config: reload rejected, keeping previous configuration")
		return
	}
	l.log.Info().Msg("config: reloading")
	prev := l.cfg.Settings
	l.cfg = next
	s := next.Settings
	l.themeVars.Store(&next.Vars)
	cw, ch := l.cellSize()
	l.margin = marginPx(s.Layout.Margin, cw, ch)
	applyBarPanelGeometry(l.b.p, prev, s, l.margin)
	applyBarSurface(l.b.p, s, l.fx.set.HasBg())
	applyBarSpacing(l.b.p, l.b.mon.Scale(), s, l.vx.Size(), &l.lastVertPad)
	configureMotion(&l.ptr, &l.springs, s.Motion)
	l.configureInput(s)
	l.clicks.reset()
	l.clicksDone()
	l.clickAt.stop()
	l.warnMultiClicks()
	l.springs.reset()
	l.drawers.reset()
	l.drawerAt.stop()
	l.tooltips.reset()
	l.tipAt.stop()
	l.fx.resetCaches()
	l.b.menus.SetTheme(compileMenuTheme(next.Menus, next.Vars))
	l.b.menus.SetSwitchOnHover(s.Menus.SwitchOnHover)
	l.b.menus.SetAlign(s.Menus.Align.Click, s.Menus.Align.Hover)
	l.b.menus.SetMargin(s.Menus.Margin.Menu, s.Menus.Margin.Tooltip)
	l.syncMargin()
	l.fx.revFx, l.fx.revOn = loadRevealEffect(l.fx.set, s.FullscreenReveal.Val.Effect, l.log)
	if layer, _ := l.revAnim.SyncEffect(l.fx.revOn, s.FullscreenReveal.Val.Duration.Go()); layer != "" {
		l.setLayer(layer)
	}
	l.shaper.Configure(l.shaperOptions())
	icon.ResetTheme()
	l.engine.Reload(next)
	l.hoverAt.arm(l.engine.HoverDue())
	l.lay.Configure(l.w, s, next.Join)
	l.syncLayout()
	// Reseed the fresh slot tables with every runner's last output: kept
	// modules must not blank out until their next event.
	l.engine.Snapshots(func(side core.Side, idx int, levels [][]module.Segment) {
		l.lay.SetSnapshot(int(side), idx, levels)
	})
	l.render()
}

// kittyReloaded puts back what a kitty config reload resets.
func (l *barLoop) kittyReloaded() {
	l.lastVertPad = -1
	applyBarSurface(l.b.p, l.cfg.Settings, l.fx.set.HasBg())
	l.b.menus.SetTheme(compileMenuTheme(l.cfg.Menus, l.cfg.Vars))
	applyBarSpacing(l.b.p, l.b.mon.Scale(), l.cfg.Settings, l.vx.Size(), &l.lastVertPad)
	l.fx.backdropSynced = false
	// the reload turned the tick off with everything else
	l.fx.tickOn = false
	if l.fx.set != nil {
		if err := l.b.p.Event(effects.Event); err != nil {
			l.log.Warn().Msgf("shaders: %v", err)
		}
	}
	l.render()
}

// activateShaders switches to a pipeline the instance just loaded.
func (l *barLoop) activateShaders(dir string) {
	if dir == "" || (l.fx.set != nil && dir == l.fx.dir) {
		return
	}
	set, err := effects.Load(dir)
	if err == nil {
		err = l.b.p.Event(effects.Event)
	}
	if err != nil {
		l.log.Warn().Msgf("shaders: live activation: %v", err)
		return
	}
	l.bindTheme(set)
	l.engine.ApplyEffects(set)
	l.fx.use(l.vx, set, dir, l.cfg.Settings.FullscreenReveal.Val.Effect, l.log)
	if layer, _ := l.revAnim.SyncEffect(l.fx.revOn, l.cfg.Settings.FullscreenReveal.Val.Duration.Go()); layer != "" {
		l.setLayer(layer)
	}
	applyBarSurface(l.b.p, l.cfg.Settings, set.HasBg())
	l.render()
}

func (l *barLoop) reveal(rev revealSignal) {
	now := time.Now()
	dur := l.cfg.Settings.FullscreenReveal.Val.Duration.Go()
	revOn := l.fx.revOn
	if rev.on {
		// the buffer is already alpha=0 (or there is no shader effect):
		// promote first, then refresh cells
		if layer := l.revAnim.StartReveal(now, rev.origin, dur, revOn); layer != "" {
			l.setLayer(layer)
		}
		if revOn && dur > 0 {
			l.render()
		}
		return
	}
	if layer := l.revAnim.StartHide(now, rev.origin, rev.snap, dur, revOn); layer != "" {
		l.setLayer(layer)
	}
	if revOn {
		l.render()
	}
}

func (l *barLoop) updates(u core.Update) {
	l.lay.SetSnapshot(int(u.Side), u.Index, u.Levels)
	l.ctl.updatesSeen++
	// bound the drain so a busy producer cannot starve input or timers.
	updates := l.engine.Updates()
	for range len(updates) {
		u = <-updates
		l.lay.SetSnapshot(int(u.Side), u.Index, u.Levels)
		l.ctl.updatesSeen++
	}
	if !l.deferSnapshot(time.Now()) {
		l.paintSnapshot()
	}
}

// draw isolated updates immediately. a burst shares one deadline anchored
// to the last paint, so continuous updates cannot push it back.
func (l *barLoop) deferSnapshot(now time.Time) bool {
	if now.Sub(l.lastUpdate) >= 6*time.Millisecond {
		return false
	}
	if l.updateAt.c == nil {
		l.updateAt.arm(l.lastUpdate.Add(8*time.Millisecond), true)
	}
	return true
}

func (l *barLoop) paintSnapshot() {
	l.updateAt.stop()
	l.lastUpdate = time.Now()
	l.render()
	now := time.Now()
	l.tooltips.onRefresh(max(l.vx.Size().YPixel/2, 1), l.cellWidthPx(), l.lay, l.cfg, now)
	l.tipAt.arm(l.tooltips.nextDeadline())
	l.maybeReplyReady()
}

func (l *barLoop) loop(userSignals <-chan os.Signal, resumeCh <-chan ResumeEvent) int {
	defer l.updateAt.stop()
	b := l.b
	paused := effects.PauseChanged()

	for {
		if l.pending != nil {
			ev := l.pending
			l.pending = nil
			if l.screen(ev) {
				return 0
			}
			continue
		}

		select {
		case ev := <-l.events:
			if l.screen(ev) {
				return 0
			}
			l.maybeReplyReady()

		case u := <-l.engine.Updates():
			l.updates(u)
		case <-l.updateAt.c:
			l.paintSnapshot()

		case s := <-userSignals:
			l.log.Debug().Msgf("full render: %s", canonicalSignalName(s))
			l.fullResize()

		case resumeEv := <-resumeCh:
			l.log.Info().Msgf("waking from suspend (%s)", resumeEv.Source)
			l.engine.Wake()
			l.fullResize()

		case <-b.p.Done():
			l.log.Warn().Msgf("panel gone: %v", b.p.Err())
			return 1

		case <-b.quit:
			return 0

		case <-b.kittyReloads.c:
			l.kittyReloaded()

		case rl := <-b.reloads.c:
			l.reload(rl)

		case s := <-l.engine.Restarts():
			l.engine.RestartSlot(s)

		case dir := <-b.shaders.c:
			l.activateShaders(dir)

		case <-paused:
			paused = effects.PauseChanged()
			l.render()

		case fsOn := <-b.fullscreen.c:
			if l.revAnim.SetFullscreen(fsOn, l.fx.revOn, l.cfg.Settings.FullscreenReveal.Val.Duration.Go()) {
				l.render()
			}

		case rev := <-b.reveal.c:
			l.reveal(rev)

		case call := <-l.ctl.srv.Calls():
			if l.control(call) {
				return 0
			}

		case <-l.ctl.wait.c:
			l.ctl.wait.t, l.ctl.wait.c = nil, nil
			l.render()
			if l.ctl.waitRep != nil {
				l.ctl.waitRep <- l.sizeResp()
				l.ctl.waitRep = nil
			}

		case <-l.drawerAt.c:
			l.drawerAt.t, l.drawerAt.c = nil, nil
			now := time.Now()
			if l.drawers.expire(l.lay, now) {
				l.render()
			}
			l.drawerAt.arm(l.drawers.nextDeadline())

		case <-l.clickAt.c:
			l.clickAt.t, l.clickAt.c = nil, nil
			l.runClicks(l.clicks.due(time.Now()))
			l.clicksDone()
			l.clickAt.arm(l.clicks.deadline())

		case <-l.hoverAt.c:
			l.hoverAt.t, l.hoverAt.c = nil, nil
			l.engine.RunHovers(time.Now())
			l.hoverAt.arm(l.engine.HoverDue())

		case <-l.tipAt.c:
			l.tipAt.t, l.tipAt.c = nil, nil
			now := time.Now()
			l.tooltips.onTick(now, l.cfg)
			l.tipAt.arm(l.tooltips.nextDeadline())

		case <-l.frames.c:
			if l.revAnim.SuppressRender() {
				l.frames.moving = false
			} else {
				l.render()
			}
			l.frames.stopIfIdle()
		}
	}
}

func (l *barLoop) sizeResp() preview.ControlResp {
	sz := l.vx.Size()
	s := l.cfg.Settings
	barH := sz.YPixel
	if s.Layout.Height.Px && s.Layout.Height.Value > 0 {
		phys := int(math.Round(float64(s.Layout.Height.Value) * l.b.mon.Scale()))
		if phys > barH {
			barH = phys
		}
	}
	return preview.ControlResp{
		OK:           true,
		Width:        sz.XPixel,
		Height:       barH,
		Cols:         sz.Cols,
		Rows:         sz.Rows,
		Edge:         s.Layout.Edge,
		MarginTop:    l.margin[0],
		MarginBottom: l.margin[2],
	}
}

func (l *barLoop) ready() bool {
	sz := l.vx.Size()
	return sz.XPixel > 0 && sz.YPixel > 0 && l.ctl.updatesSeen > 0
}

func (l *barLoop) maybeReplyReady() {
	if l.ctl.readyRep != nil && l.ready() {
		l.ctl.readyRep <- l.sizeResp()
		l.ctl.readyRep = nil
	}
}

// synthHitPos finds where a synthesized pointer should land on modName, or on
// the group configured under that name.
func (l *barLoop) synthHitPos(modName, region string) (col, xPx, yPx int, ok bool) {
	sz := l.vx.Size()
	cw := 1
	if sz.Cols > 0 {
		cw = max(sz.XPixel/sz.Cols, 1)
	}
	side, idx, found := l.engine.FindSlot(modName)
	if !found {
		for _, g := range l.cfg.Groups {
			if g.Name != "" && g.Name == modName {
				if gx0, gx1, gok := l.lay.GroupSpanPx(g.ID, cw); gok {
					midX := (gx0 + gx1) / 2
					return midX / cw, midX, max(sz.YPixel/2, 1), true
				}
			}
		}
		return 0, 0, 0, false
	}
	x0, x1, ok := l.lay.SpanPx(tui.Hit{Side: int(side), Index: idx, Region: region}, cw)
	if !ok && region == "" {
		for x := 0; x < l.w*cw; x++ {
			if h, found, _ := l.lay.HitAtPixel(x, 0, cw); found && h.Side == int(side) && h.Index == idx {
				x0, x1, ok = x, x+1, true
				break
			}
		}
	}
	if !ok {
		return 0, 0, 0, false
	}
	mid := (x0 + x1) / 2
	return mid / cw, mid, max(sz.YPixel/2, 1), true
}

// control answers one preview harness call and reports whether the bar
// should exit.
func (l *barLoop) control(call preview.ControlCall) bool {
	pointer := func(types ...vaxis.EventType) {
		col, xPx, yPx, ok := l.synthHitPos(call.Req.Module, call.Req.Region)
		if !ok {
			call.Reply <- preview.ControlResp{Error: fmt.Sprintf("module %q not found", call.Req.Module)}
			return
		}
		for _, t := range types {
			ev := vaxis.Mouse{EventType: t, Col: col, Row: 0, XPixel: xPx, YPixel: yPx}
			if t != vaxis.EventMotion {
				ev.Button = vaxis.MouseLeftButton
			}
			l.screen(ev)
		}
		l.render()
		call.Reply <- l.sizeResp()
	}
	switch call.Req.Op {
	case "ready":
		if l.ready() {
			call.Reply <- l.sizeResp()
		} else {
			l.ctl.readyRep = call.Reply
		}
	case "info":
		call.Reply <- l.sizeResp()
	case "hover":
		pointer(vaxis.EventMotion)
	case "press":
		pointer(vaxis.EventMotion, vaxis.EventPress)
	case "click":
		pointer(vaxis.EventMotion, vaxis.EventPress, vaxis.EventRelease)
	case "leave":
		l.screen(vaxis.Mouse{EventType: vaxis.EventLeave})
		l.render()
		call.Reply <- l.sizeResp()
	case "wait":
		d := time.Duration(max(call.Req.Ms, 1)) * time.Millisecond
		l.ctl.wait.arm(time.Now().Add(d), true)
		l.ctl.waitRep = call.Reply
	case "quit":
		call.Reply <- preview.ControlResp{OK: true}
		return true
	default:
		call.Reply <- preview.ControlResp{Error: "unknown op " + call.Req.Op}
	}
	return false
}
