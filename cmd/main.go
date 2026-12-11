// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/core"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/glow"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/lookup/colors"
	_ "github.com/nekorg/pawbar/internal/modules/builtin"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/nekorg/pawbar/internal/preview"
	"github.com/nekorg/pawbar/internal/scale"
	"github.com/nekorg/pawbar/internal/textrun"
	"github.com/nekorg/pawbar/internal/tui"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/nekorg/pawbar/pkg/menus/wire"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

func init() {
	katnip.RegisterFunc("pawbar", mainLoop)
	// Register the generic menu-host identity last, so every menu kind is
	// in the registry before a re-exec'd host dispatches on it. cmd's init
	// runs after the menus/module packages it imports have registered.
	menus.RegisterHost()
}

// Pawbar parses flags and supervises one bar panel per monitor. The kitty
// child process never reaches this function (katnip intercepts it at
// init), so settings travel to the panel through PAWBAR_* environment
// variables — including PAWBAR_OUTPUT, which tells each panel process
// which monitor it is on.
func Pawbar() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "defaults":
			os.Exit(printDefaults(os.Args[2:]))
		case "preview":
			os.Exit(runPreviewCmd(os.Args[2:]))
		case "screenshot":
			os.Exit(runScreenshotCmd(os.Args[2:]))
		case "shaders":
			os.Exit(runShadersCmd(os.Args[2:]))
		}
	}

	cfgFlag := flag.String("config", "", "config file `path` (default ~/.config/pawbar/pawbar.yaml)")
	strictFlag := flag.Bool("strict", false, "refuse to start on any config issue")
	checkFlag := flag.Bool("check", false, "validate the config and exit")
	resolvedFlag := flag.Bool("resolved", false, "print the resolved per-slot configuration and exit")
	exitFlag := flag.Bool("exit-without-monitors", false, "exit instead of waiting when the compositor reports no monitors")
	var outputFlag outputList
	flag.Var(&outputFlag, "output", "monitor(s) to put a bar on, overriding bar.outputs; repeatable, or `all`/`none`")
	flag.Parse()

	if *cfgFlag != "" {
		os.Setenv("PAWBAR_CONFIG", *cfgFlag)
	}
	if *strictFlag {
		os.Setenv("PAWBAR_STRICT", "1")
	}
	if *checkFlag {
		os.Exit(checkConfig())
	}
	if *resolvedFlag {
		os.Exit(dumpResolved(outputFlag.one()))
	}
	if args := flag.Args(); len(args) > 0 {
		switch args[0] {
		case "defaults":
			os.Exit(printDefaults(args[1:]))
		case "preview":
			os.Exit(runPreviewCmd(args[1:]))
		case "screenshot":
			os.Exit(runScreenshotCmd(args[1:]))
		case "shaders":
			os.Exit(runShadersCmd(args[1:]))
		}
		fmt.Fprintf(os.Stderr, "unknown command %q (valid: defaults, preview, screenshot, shaders)\n", args[0])
		os.Exit(2)
	}

	os.Exit(supervise(outputFlag.sel(), *exitFlag))
}

// supervise runs the panel supervisor until a signal stops it.
func supervise(flagSel *config.OutputSel, exitWithoutMonitors bool) int {
	lock, holder, err := acquireLock()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pawbar is already running")
		if holder > 0 {
			fmt.Fprintf(os.Stderr, " (pid %d)", holder)
		}
		fmt.Fprintf(os.Stderr, "\none pawbar puts a bar on every monitor; stop that one first\n(%v)\n", err)
		return 1
	}
	defer lock.Close()

	log := logging.Setup(os.Stderr)

	// The supervisor needs the bar-global settings even when --output
	// pins the selection: how many kitty processes to run is in there too.
	f, issues := config.Read(configPath())
	if issues.Fatal() {
		// The panels report config problems in full; the supervisor
		// only needs to know which monitors to cover.
		log.Warn().Msg("config: unreadable, putting a bar on every monitor")
	}
	sel := f.Bar.Outputs
	if flagSel != nil {
		sel = *flagSel
	}
	if sel.Empty() {
		log.Error().Msg("no monitors selected (bar.outputs: none), nothing to do")
		return 1
	}
	log.Info().Msgf("monitors: %s", sel)

	s := newSupervisor(log, sel, flagSel, f)
	// The flag only ever turns waiting off, so it needs no "was it set"
	// bookkeeping: either side asking to leave is enough.
	s.exitWithoutMonitors = exitWithoutMonitors || f.Bar.ExitWithoutMonitors
	return s.run()
}

// barPanelConfig is the kitty panel every bar runs in, pinned to output.
// The kitty tuning is not here: it is instance-wide (see hostOverrides),
// because a panel sharing an instance cannot carry its own.
func barPanelConfig(output string, bar config.BarSettings) katnip.Config {
	hVal := bar.Height.Value
	if hVal <= 0 {
		hVal = 1
	}
	unit := katnip.UnitCells
	if bar.Height.Px {
		unit = katnip.UnitPixels
	}
	sz := katnip.Vector{X: 0, Y: hVal}
	if bar.Edge == "left" || bar.Edge == "right" {
		sz = katnip.Vector{X: hVal, Y: 0}
	}
	cfg := katnip.Config{
		Size:        sz,
		SizeUnit:    unit,
		Margin:      bar.Margin.Katnip(),
		Edge:        bar.KatnipEdge(),
		FocusPolicy: katnip.FocusNotAllowed,
		OutputName:  output,
	}
	if !bar.ExclusiveZone.Auto {
		ez := bar.ExclusiveZone.Value
		cfg.ExclusiveZone = &ez
		cfg.OverrideExclusiveZone = true
	}
	return cfg
}

func applyBarSurface(k *katnip.Kitty, bar config.BarSettings, backdrop bool) {
	bgRGB, hasBg, opacity := bar.ResolvedSurface(backdrop)
	if hasBg {
		_ = k.SetColors(map[string]any{"background": bgRGB})
	}
	_ = k.SetOpacity(opacity)
}

func barBgAlpha(bar config.BarSettings) (alpha float64, wantsBackdrop bool) {
	alpha = 1.0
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

func syncBarBackdrop(k *katnip.Kitty, bar config.BarSettings, painter *effects.Painter, active bool) {
	if active {
		bgRGB, hasBg, _ := bar.ResolvedSurface(true)
		if hasBg {
			_ = k.SetColors(map[string]any{"background": bgRGB})
		}
		_ = k.SetOpacity(0.0)
		alpha, _ := barBgAlpha(bar)
		painter.SetBackdrop(true, alpha)
		return
	}
	painter.SetBackdrop(false, 1.0)
	applyBarSurface(k, bar, false)
}

// returns the kitty terminal grid font family; empty for proportional fonts so kitty keeps a monospace grid.
func kittyFontFamily(f module.FontSpec) string {
	if f.Proportional {
		return ""
	}
	return f.Family
}

func applyBarSpacing(k *katnip.Kitty, bar config.BarSettings, sz vaxis.Resize, lastPad *float64) {
	padPt := 0.0
	if bar.Height.Px && bar.Height.Value > 0 && (bar.Edge == "top" || bar.Edge == "bottom" || bar.Edge == "") && sz.Rows > 0 && sz.YPixel > 0 {
		f := scale.Factor()
		cellHLog := float64(sz.YPixel) / float64(sz.Rows) / f
		targetRows := max(bar.Rows, 1)
		if float64(targetRows)*cellHLog > float64(bar.Height.Value) {
			targetRows = sz.Rows
		}
		padLog := (float64(bar.Height.Value) - float64(targetRows)*cellHLog) / 2.0
		if padLog > 0.5 {
			// kitty set-spacing takes points (96 dpi -> 0.75 pt per logical px)
			padPt = padLog * 0.75
		}
	}
	if math.Abs(padPt-*lastPad) <= 0.1 {
		return
	}
	*lastPad = padPt
	_ = k.SetSpacing(map[string]any{"padding-top": padPt, "padding-bottom": padPt})
}

func applyBarPanelGeometry(k *katnip.Kitty, prev, next config.BarSettings) {
	if prev.Edge == next.Edge && prev.Margin == next.Margin &&
		prev.Height.Equal(next.Height) && prev.ExclusiveZone.Equal(next.ExclusiveZone) &&
		prev.Rows == next.Rows {
		return
	}
	hVal := next.Height.Value
	if hVal <= 0 {
		hVal = 1
	}
	suffix := ""
	if next.Height.Px {
		suffix = "px"
	}
	settings := []string{
		"edge=" + next.KatnipEdge().String(),
		fmt.Sprintf("margin-top=%d", next.Margin.Top),
		fmt.Sprintf("margin-bottom=%d", next.Margin.Bottom),
		fmt.Sprintf("margin-left=%d", next.Margin.Left),
		fmt.Sprintf("margin-right=%d", next.Margin.Right),
	}
	if next.Edge == "left" || next.Edge == "right" {
		settings = append(settings, "columns="+strconv.Itoa(hVal)+suffix, "lines=0")
	} else {
		settings = append(settings, "lines="+strconv.Itoa(hVal)+suffix, "columns=0")
	}
	if !next.ExclusiveZone.Auto {
		settings = append(settings,
			fmt.Sprintf("exclusive-zone=%d", next.ExclusiveZone.Value),
			"override-exclusive-zone=yes",
		)
	} else {
		settings = append(settings, "override-exclusive-zone=no")
	}
	_ = k.SetPanelSettings(settings)
}

func barThicknessPx(b config.BarSettings) int {
	if b.Height.Px && b.Height.Value > 0 {
		return b.Height.Value
	}
	return 0
}

func compileMenuTheme(m config.MenuSettings) wire.MenuTheme {
	t := wire.MenuTheme{
		PadX: m.Padding.X,
		PadY: m.Padding.Y,
	}
	if m.Opacity != nil {
		t.HasOpacity = true
		t.Opacity = *m.Opacity
	}
	setCol := func(raw string, dst *uint32, has *bool) {
		if raw == "" {
			return
		}
		if sc, err := config.ParseSurfaceColor(raw); err == nil && sc.HasRGB {
			*dst = sc.RGB
			*has = true
		}
	}
	setCol(m.Bg, &t.Bg, &t.HasBg)
	setCol(m.Fg, &t.Fg, &t.HasFg)
	setCol(m.HoverBg, &t.HoverBg, &t.HasHoverBg)
	setCol(m.HoverFg, &t.HoverFg, &t.HasHoverFg)
	setCol(m.PressBg, &t.PressBg, &t.HasPressBg)
	setCol(m.PressFg, &t.PressFg, &t.HasPressFg)
	setCol(m.DisabledFg, &t.DisabledFg, &t.HasDisabled)
	setCol(m.SeparatorFg, &t.SeparatorFg, &t.HasSep)
	if m.Effects != nil {
		for _, name := range m.Effects.Order {
			spec := m.Effects.Items[name]
			me := wire.MenuEffect{Name: name, Off: spec.Off}
			if len(spec.Params) > 0 {
				me.Params = make(map[string]wire.MenuEffectVal, len(spec.Params))
				for k, v := range spec.Params {
					ev := wire.MenuEffectVal{Nums: slices.Clone(v.Nums)}
					if strings.HasPrefix(v.Color, "@") {
						ev.Theme = v.Color
					} else if v.Color != "" {
						ev.Color = v.Color
					}
					me.Params[k] = ev
				}
			}
			t.Effects = append(t.Effects, me)
		}
	}
	return t
}

// outputList collects repeated (or comma-separated) --output flags.
type outputList []string

func (o *outputList) String() string { return strings.Join(*o, ",") }

func (o *outputList) Set(v string) error {
	for _, name := range strings.Split(v, ",") {
		if name = strings.TrimSpace(name); name != "" {
			*o = append(*o, name)
		}
	}
	return nil
}

// sel turns the flag into an output selection, nil when unset so the
// config decides.
func (o outputList) sel() *config.OutputSel {
	if len(o) == 0 {
		return nil
	}
	s := &config.OutputSel{}
	for _, name := range o {
		switch name {
		case "all":
			return &config.OutputSel{All: true}
		case "none":
			return &config.OutputSel{}
		default:
			s.Names = append(s.Names, name)
		}
	}
	return s
}

// one returns the single output named on the command line, for the
// introspection commands that render one bar's configuration.
func (o outputList) one() string {
	if len(o) == 0 {
		return ""
	}
	return o[0]
}

func configPath() string {
	if p := os.Getenv("PAWBAR_CONFIG"); p != "" {
		return p
	}
	return os.Getenv("HOME") + "/.config/pawbar/pawbar.yaml"
}

// checkConfig validates the config and reports every issue; exit status 1
// when any exist. Every per-output section is compiled too: a bar that only
// exists on the second monitor must still be checkable from the first.
func checkConfig() int {
	path := configPath()
	f, issues := config.Read(path)
	_, ci := config.Compile(f)
	issues = append(issues, ci...)
	for _, issue := range issues {
		fmt.Fprintf(os.Stderr, "%s:%s\n", path, issue.Error())
	}
	bad := len(issues) > 0

	for _, name := range f.OutputNames() {
		_, oi := config.Compile(f.For(name))
		for _, issue := range oi {
			// Issues from the shared base document were reported above.
			if slices.ContainsFunc(ci, func(c config.Issue) bool { return c == issue }) {
				continue
			}
			bad = true
			fmt.Fprintf(os.Stderr, "%s:%s: %s\n", path, name, issue.Error())
		}
	}

	// a missing slangc is the machine, not the config: report, do not fail
	if f.Bar.Shaders.Enabled {
		if _, err := shaderProblem(f.Bar.Kitty); err != nil {
			fmt.Fprintf(os.Stderr, "shaders: %v. shader effects are off\n", err)
		} else {
			fmt.Println("shaders: OK")
		}
	}

	if bad {
		return 1
	}
	fmt.Printf("%s: OK\n", path)
	return 0
}

func mainLoop(kitty *katnip.Kitty, rw io.ReadWriter) int {
	log := logging.Setup(rw)

	strictEnv := os.Getenv("PAWBAR_STRICT") != ""
	output := monitor.Self()
	if output != "" {
		log = log.With().Str("output", output).Logger()
		logging.Log = log
	}

	f, issues := config.Read(configPath())
	bar, compileIssues := config.Compile(f.For(output))
	issues = append(issues, compileIssues...)
	for _, issue := range issues {
		log.Warn().Msgf("config: %s", issue.Error())
	}
	if (bar.Settings.Strict || strictEnv) && len(issues) > 0 {
		log.Error().Msgf("config: strict mode, refusing to start with %d issue(s)", len(issues))
		return 1
	}

	vx, err := vaxis.New(vaxis.Options{
		EnableSGRPixels: true,
		// pawbar spawns this kitty itself, so there is nothing to detect.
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

	// A bar drives its own kitty panel over its terminal, so the escape
	// sequences go through vaxis rather than around it.
	kitty.SetWriter(vx.ControlWriter())

	menus.SetTheme(compileMenuTheme(bar.Settings.Menus))
	menus.SetBarGeometry(bar.Settings.Edge, bar.Settings.Margin.Top, bar.Settings.Margin.Bottom, bar.Settings.Margin.Left, bar.Settings.Margin.Right, barThicknessPx(bar.Settings))
	var lastVertPad float64

	// the supervisor sets this only when it loaded the pipeline into our kitty
	var fx *effects.Set
	curShaderDir := os.Getenv(effects.Env)
	if curShaderDir != "" {
		var err error
		if fx, err = effects.Load(curShaderDir); err == nil {
			err = kitty.ShaderEvent(effects.Event)
		}
		if err != nil {
			log.Warn().Msgf("shaders: %v", err)
			fx = nil
			curShaderDir = ""
		}
	}
	applyBarSurface(kitty, bar.Settings, fx.HasBg())
	glowOn := fx != nil && fx.Has("glow")
	// effects resolve @names against the theme on every render, so a reload
	// that swaps it reaches them
	var themeVars atomic.Pointer[map[string]string]
	themeVars.Store(&bar.Vars)
	bindEffectTheme := func(set *effects.Set) {
		if set == nil {
			return
		}
		set.Theme = func(name string) (r, g, b float64, ok bool) {
			v, ok := (*themeVars.Load())[name]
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
	bindEffectTheme(fx)

	defer func() {
		p := recover()
		vx.Close()
		if p != nil {
			log.Error().Str("stack", string(debug.Stack())).Msgf("unexpected error: %v", p)
		}
	}()

	win := vx.Window()
	win.Clear()

	var shaper *textrun.Shaper
	{
		size := vx.Size()
		menus.SetCellMetrics(size.Cols, size.Rows, size.XPixel, size.YPixel)
		applyBarSpacing(kitty, bar.Settings, size, &lastVertPad)
		shaper = textrun.New(textrun.Options{
			KittyCmd:      bar.Settings.Kitty.Command,
			KittyConfig:   bar.Settings.Kitty.ConfigFile(),
			FontSize:      menus.PanelFontSize,
			Family:        kittyFontFamily(bar.Settings.Font),
			BaselineNudge: bar.Settings.Text.BaselineNudge,
			// The shaper comes up in the background, so this fires off
			// the main goroutine. It only asks for a repaint; the Redraw
			// handler drops the cached cells, on the loop, where touching
			// the layout is safe.
			Notify: func() { vx.PostEvent(vaxis.Redraw{}) },
		})
		setTextCell(shaper, size)
	}

	engine := core.New(bar, log)
	engine.SetEffects(fx)
	if fixSpec := os.Getenv(preview.FixtureEnv); fixSpec != "" {
		f, err := preview.LoadFixture(fixSpec)
		if err != nil {
			log.Error().Msgf("preview fixture: %v", err)
			return 1
		}
		engine.SetModuleFactory(preview.ModuleFactory(f))
	}

	ctlSrv, err := preview.ListenControl(os.Getenv(preview.ControlEnv))
	if err != nil {
		log.Error().Msgf("preview control: %v", err)
		return 1
	}
	defer ctlSrv.Close()

	w, h := win.Size()
	log.Debug().Msgf("panel size (cells): %d, %d", w, h)
	lay := tui.New(vx, shaper, w, bar.Settings, bar.GapStyle)
	lay.SetSlotCounts(engine.SlotCounts())
	lay.SetSpacerSlots(engine.SpacerSlots())
	lay.SetSlotPriorities(engine.SlotPriorities())
	lay.SetGroups(bar.Groups, engine.SlotGroups())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	screenEvents := vx.Events()
	userSignals := setupUserSignals()
	resumeCh := watchResume(ctx)

	reloadCh, werr := core.WatchConfig(ctx.Done(), configPath(), log)
	if werr != nil {
		log.Warn().Msgf("config: hot reload disabled: %v", werr)
	}

	engine.Start()
	defer engine.Stop()

	mouseShape := vaxis.MouseShapeDefault

	// pending is the one event pulled off the queue while collapsing a burst
	// of pointer motion. It is handled on the next turn, so ordering holds.
	var pending vaxis.Event
	// lastHit is what the previous motion resolved to.
	type hitState struct {
		hit   tui.Hit
		ok    bool
		group int
	}
	var lastHit hitState
	haveLastHit := false

	type staticFxInst struct {
		p     effects.Params
		start time.Time
	}

	// glow follows hoverHit, the slot under the pointer, when that slot is
	// clickable. frameTick runs only while something moves: the glow fading
	// or sliding, an Animated effect on screen, a Trigger effect's run.
	var (
		anim             glow.Anim
		revAnim          revealAnim
		painter          = effects.NewPainter(vx, fx)
		glowFx, _        = fx.New("glow")
		revFx, revOn     = loadRevealEffect(fx, bar.Settings.FullscreenReveal.Effect, log)
		lastGlowSpec     *module.EffectSpec
		ptr              pointerState
		springs          springPool
		drawers          drawerCtrl
		drawerTimer      *time.Timer
		drawerTick       <-chan time.Time
		tooltips         tooltipCtrl
		tooltipTimer     *time.Timer
		tooltipTick      <-chan time.Time
		barFx            = map[string]*staticFxInst{}
		groupFx          = map[int]map[string]*staticFxInst{}
		moving           bool
		frameTicker      *time.Ticker
		frameTick        <-chan time.Time
		bgBackdropSynced bool
		bgBackdropOn     bool
	)
	ptr.configure(*bar.Settings.HoverInMs, *bar.Settings.HoverOutMs, *bar.Settings.PressMs)
	springs.configure(*bar.Settings.SpringStiffness, *bar.Settings.SpringDamping)
	armDrawerTimer := func(now time.Time) {
		at, ok := drawers.nextDeadline()
		if !ok {
			if drawerTimer != nil {
				drawerTimer.Stop()
				drawerTimer, drawerTick = nil, nil
			}
			return
		}
		d := max(at.Sub(now), time.Millisecond)
		if drawerTimer == nil {
			drawerTimer = time.NewTimer(d)
			drawerTick = drawerTimer.C
		} else {
			drawerTimer.Reset(d)
		}
	}
	armTooltipTimer := func(now time.Time) {
		at, ok := tooltips.nextDeadline()
		if !ok {
			if tooltipTimer != nil {
				tooltipTimer.Stop()
				tooltipTimer, tooltipTick = nil, nil
			}
			return
		}
		d := max(at.Sub(now), time.Millisecond)
		if tooltipTimer == nil {
			tooltipTimer = time.NewTimer(d)
			tooltipTick = tooltipTimer.C
		} else {
			tooltipTimer.Reset(d)
		}
	}
	cellWidthPx := func() int {
		sz := vx.Size()
		if sz.Cols <= 0 || sz.XPixel <= 0 {
			return 0
		}
		return max(sz.XPixel/sz.Cols, 1)
	}
	evalStaticFx := func(cache map[string]*staticFxInst, specSet *module.Effects) []staticFxInst {
		if fx == nil || specSet == nil {
			return nil
		}
		out := make([]staticFxInst, 0, len(specSet.Order))
		for _, name := range specSet.Order {
			if name == "glow" {
				continue
			}
			spec := specSet.Items[name]
			if spec.Off {
				continue
			}
			inst, ok := cache[name]
			if !ok {
				p, found := fx.New(name)
				if !found {
					continue
				}
				inst = &staticFxInst{p: p, start: time.Now()}
				cache[name] = inst
			}
			for k, v := range spec.Params {
				if module.IsStateParam(inst.p, k) {
					_ = v.Apply(inst.p, k)
				}
			}
			snap := inst.p.Snapshot()
			for k, v := range spec.Params {
				if module.IsStateParam(inst.p, k) {
					continue
				}
				_ = v.Apply(snap, k)
			}
			out = append(out, staticFxInst{p: snap, start: inst.start})
		}
		return out
	}
	setBarLayer := func(layer string) {
		if err := kitty.Dispatch("resize-os-window", map[string]any{
			"action":      "os-panel",
			"incremental": true,
			"os_panel":    []string{"layer=" + layer},
		}); err != nil {
			log.Debug().Msgf("reveal: layer=%s: %v", layer, err)
		}
	}
	// placeEffects writes the strip for the cells just laid out: module
	// effects in bar order, the glow on top. Called on every frame, so an
	// effect follows its module when it changes width. Returns true when the
	// caller should skip vx.Render (the committed alpha=0 buffer is already live).
	placeEffects := func() bool {
		if fx == nil {
			return false
		}
		now := time.Now()
		step := revAnim.Step(now)
		if step.setLayer != "" {
			setBarLayer(step.setLayer)
		}
		if step.skipRender {
			moving = false
			return true
		}
		sz := vx.Size()
		cw := 0
		if sz.Cols > 0 {
			cw = sz.XPixel / sz.Cols
		}
		var entries []effects.Entry
		moving = ptr.step(now)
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
		if bar.Settings.Effects != nil && sz.XPixel > 0 {
			bClip := clipFor(barUnitKey())
			bhv, bpr := ptr.easeBar()
			for _, inst := range evalStaticFx(barFx, bar.Settings.Effects) {
				d := inst.p.Decl()
				st := d.EffectiveStage()
				bState, bSince := ptr.stateBar(inst.start, d.Trigger > 0, now)
				if d.Trigger > 0 {
					if inst.start.IsZero() || bSince >= time.Duration(d.Trigger)*time.Millisecond {
						continue
					}
					moving = true
				}
				moving = moving || d.Animated
				ent := effects.Entry{
					X0: 0, X1: sz.XPixel, Y0: 0, Y1: 0,
					State: bState, Hover: bhv, Press: bpr, Eased: true,
					ClipID: bClip, Since: bSince, Params: inst.p,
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
			g := bar.GroupByID(gs.ID)
			if g == nil || g.Effects == nil {
				continue
			}
			cache := groupFx[gs.ID]
			if cache == nil {
				cache = map[string]*staticFxInst{}
				groupFx[gs.ID] = cache
			}
			gClip := clipFor(groupKey(gs.ID))
			ghv, gpr := ptr.easeGroup(gs.ID)
			var actRect, hovRect [4]int
			var hasAct, hasHov, rectsComputed bool
			for _, inst := range evalStaticFx(cache, g.Effects) {
				d := inst.p.Decl()
				st := d.EffectiveStage()
				if st == effects.StageBg || st == effects.StageBgPost {
					hasBgEntry = true
					if st == effects.StageBg && d.HasMask {
						groupMaskClip[gs.ID] = gClip
					}
				}
				gState, gSince := ptr.stateGroup(gs.ID, inst.start, d.Trigger > 0, now)
				if d.Trigger > 0 {
					if inst.start.IsZero() || gSince >= time.Duration(d.Trigger)*time.Millisecond {
						continue
					}
					moving = true
				}
				moving = moving || d.Animated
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
					Since: gSince, Params: inst.p, Content: gs.Content,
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
		if sz := vx.Size(); sz.Rows > 0 && sz.YPixel > 0 {
			ch = max(sz.YPixel/sz.Rows, 1)
		}
		padTopPx := int(math.Round(lastVertPad / 0.75 * scale.Factor()))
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
			moving = moving || d.Animated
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
				Since: since, Params: p, Content: r.Content,
			})
		}
		entries = append(entries, barFgEntries...)
		_, wantsBgFromSurface := barBgAlpha(bar.Settings)
		wantBackdrop := fx.HasBg() && (hasBgEntry || wantsBgFromSurface)
		if !bgBackdropSynced || wantBackdrop != bgBackdropOn {
			syncBarBackdrop(kitty, bar.Settings, painter, wantBackdrop)
			bgBackdropSynced = true
			bgBackdropOn = wantBackdrop
		}
		if glowOn {
			gx0, gx1, ok := lay.SpanPx(ptr.hoverHit, cw)
			spec := lay.HoverGlow(ptr.hoverHit)
			if ptr.hovering && ok && cw > 0 && engine.Interactive(core.Side(ptr.hoverHit.Side), ptr.hoverHit.Index) && (spec == nil || !spec.Off) {
				anim.Show(gx0, gx1, now)
				lastGlowSpec = spec
			} else {
				anim.Hide(now)
			}
			moving = moving || anim.Moving(now)
			if x0, x1, a := anim.At(now); a > 0 {
				p := glowFx.Snapshot()
				scale := 1.0
				if lastGlowSpec != nil {
					for k, v := range lastGlowSpec.Params {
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
					Since: gSince, Params: p, Pointer: true,
				})
			}
		}
		if step.active && revOn && sz.XPixel > 0 {
			p := revFx.Snapshot()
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
		if painter.Draw(entries) {
			moving = true
		}
		if revAnim.phase == revealHiddenBehindFS {
			// one transparent frame behind fullscreen; do not tick while occluded
			moving = false
		}
		if moving && frameTicker == nil {
			frameTicker = time.NewTicker(16 * time.Millisecond)
			frameTick = frameTicker.C
		}
		return false
	}
	render := func() {
		if revAnim.SuppressRender() {
			return
		}
		lay.Render(win)
		if placeEffects() {
			return
		}
		vx.Render()
		if vx.Size().XPixel > 0 {
			revAnim.MarkOccludedDrawn()
		}
	}
	// fullResize repaints every cell instead of diffing. It is also the way
	// back from a desync: if the terminal ever disagreed with the model about
	// where a grapheme ended, only a full repaint clears the stale columns.
	fullResize := func() {
		revAnim.InvalidateOccluded()
		win = vx.Window()
		w, h = win.Size()
		lay.Resize(w)
		lay.Render(win)
		if placeEffects() {
			return
		}
		vx.Refresh()
		if vx.Size().XPixel > 0 {
			revAnim.MarkOccludedDrawn()
		}
	}

	render()

	// handleScreen runs one terminal event and reports whether the bar
	// should exit.
	handleScreen := func(ev vaxis.Event) bool {
		switch ev := ev.(type) {
		case vaxis.Resize:
			// vaxis only tracks the new geometry if we hand the event
			// back; without this Window().Size() and the cell buffers
			// stay at whatever init measured.
			vx.Resize(ev)
			menus.SetCellMetrics(ev.Cols, ev.Rows, ev.XPixel, ev.YPixel)
			setTextCell(shaper, vx.Size())
			// A resize is how a mode or scale change on this output
			// reaches the bar; the cached geometry is now stale.
			monitor.Invalidate()
			applyBarSpacing(kitty, bar.Settings, vx.Size(), &lastVertPad)
			fullResize()
			log.Debug().Msgf("panel size: %d, %d", ev.XPixel, ev.YPixel)
		case vaxis.Redraw:
			// Every poster of this is something that changes how a cell
			// rasterises rather than what it says: the shaper coming up,
			// or a colour the terminal finally answered for. The cache is
			// keyed on the snapshot and knows about neither.
			lay.Invalidate()
			render()
		case vaxis.ColorThemeUpdate:
			// Indexed and default colours are resolved by asking the
			// terminal, and it has just changed its mind.
			lay.ForgetColors()
			fullResize()
		case vaxis.Key:
			if ev.String() == "Ctrl+c" {
				vx.PostEvent(vaxis.QuitEvent{})
			}
		case vaxis.FocusOut:
			menus.PointerPresent(false)
			engine.PointerLeft()
			now := time.Now()
			tooltips.hide()
			armTooltipTimer(now)
			dChanged := drawers.onLeave(lay, bar, now)
			armDrawerTimer(now)
			changed := ptr.onLeave(now)
			if dChanged || (fx != nil && changed && mouseShape == vaxis.MouseShapeDefault) {
				render()
			}
			updateMouseShape(vx, render, vaxis.MouseShapeDefault, &mouseShape)
			haveLastHit = false
		case vaxis.Mouse:
			if ev.EventType == vaxis.EventLeave {
				menus.PointerPresent(false)
				engine.PointerLeft()
				now := time.Now()
				tooltips.hide()
				armTooltipTimer(now)
				dChanged := drawers.onLeave(lay, bar, now)
				armDrawerTimer(now)
				changed := ptr.onLeave(now)
				if dChanged || (fx != nil && changed && mouseShape == vaxis.MouseShapeDefault) {
					render()
				}
				updateMouseShape(vx, render, vaxis.MouseShapeDefault, &mouseShape)
				haveLastHit = false
				return false
			}
			if ev.EventType == vaxis.EventMotion {
				ev = newestMotion(ev, screenEvents, &pending)
			}
			// The pointer is on this bar, so this is the bar whose menus
			// can be opened next: the warm panels belong on this monitor.
			menus.PointerPresent(true)
			if ev.EventType == vaxis.EventPress {
				tooltips.hide()
				armTooltipTimer(time.Now())
				if menus.DismissButton(ev.Button) {
					menus.BarPressed()
				}
			}
			leftHalf := true
			if sz := vx.Size(); sz.XPixel > 0 && sz.Cols > 0 {
				revAnim.NotePointer(ev.XPixel, sz.XPixel)
				// Pixel offset within the clicked cell; inverts
				// vaxis's own Col = XPixel*Cols/XPixel_total.
				rem := (ev.XPixel * sz.Cols) % sz.XPixel
				leftHalf = rem*2 < sz.XPixel
			}
			hit, ok := lay.HitAtRow(ev.Col, ev.Row, leftHalf)
			colGroup := lay.GroupAtRow(ev.Col, ev.Row)
			if colGroup == 0 && ok {
				colGroup = hit.Group
			}
			// Motion carries nothing downstream but the slot/group it landed on:
			// engine.Mouse only reads the pixels on a press.
			st := hitState{hit: hit, ok: ok, group: colGroup}
			if ev.EventType == vaxis.EventMotion && haveLastHit && st == lastHit {
				return false
			}
			prevGroups := lay.GroupAncestors(lastHit.group)
			lastHit, haveLastHit = st, true
			groups := lay.GroupAncestors(colGroup)
			now := time.Now()
			dChanged := drawers.onHoverGroups(groups, lay, bar, now)
			armDrawerTimer(now)
			engine.Mouse(core.Side(hit.Side), hit.Index, hit.Region, ev, ok)
			if ev.EventType == vaxis.EventMotion {
				tooltips.onHover(ev.Col, ev.Row, ev.YPixel, cellWidthPx(), lay, bar, now)
				armTooltipTimer(now)
				for _, gid := range groups {
					if slices.Contains(prevGroups, gid) {
						continue
					}
					if g := bar.GroupByID(gid); g != nil && len(g.On["hover"]) > 0 {
						core.RunGroupActions(g.On["hover"], log, func() {
							if lay.SetDrawerOpen(g.ID, !lay.DrawerOpen(g.ID)) {
								dChanged = true
							}
						})
					}
				}
			}
			if ev.EventType == vaxis.EventPress {
				if ev.Button == vaxis.MouseLeftButton && drawers.onClick(hit, ok, colGroup, lay, bar) {
					dChanged = true
				}
				if btn := mouseButtonName(ev); btn != "" && (!ok || !engine.SlotHandlesButton(core.Side(hit.Side), hit.Index, btn)) {
					for i := len(groups) - 1; i >= 0; i-- {
						if g := bar.GroupByID(groups[i]); g != nil && len(g.On[btn]) > 0 {
							core.RunGroupActions(g.On[btn], log, func() {
								if lay.SetDrawerOpen(g.ID, !lay.DrawerOpen(g.ID)) {
									dChanged = true
								}
							})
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
			changed := ptr.onMouseWithGroups(ev, hit, ok, groups, now)
			if dChanged || (fx != nil && changed && shape == mouseShape) {
				render()
			}
			updateMouseShape(vx, render, shape, &mouseShape)
		case vaxis.QuitEvent:
			log.Info().Msg("received exit signal")
			return true
		}
		return false
	}

	// Menu panels come from the supervisor, which pools them for every bar;
	// connect now that the bar is up so the first click does not pay for it.
	type revealSignal struct {
		on     bool
		origin float64
		snap   bool
	}
	revealCh := make(chan revealSignal, 1)
	var revealMu sync.Mutex
	menus.SetRevealHandler(func(on bool, origin float64, snap bool) {
		revealMu.Lock()
		select {
		case <-revealCh:
		default:
		}
		revealCh <- revealSignal{on: on, origin: origin, snap: snap}
		revealMu.Unlock()
	})
	fullscreenCh := make(chan bool, 1)
	var fsMu sync.Mutex
	menus.SetFullscreenHandler(func(on bool) {
		fsMu.Lock()
		select {
		case <-fullscreenCh:
		default:
		}
		fullscreenCh <- on
		fsMu.Unlock()
	})
	shadersReadyCh := make(chan string, 1)
	var shadersMu sync.Mutex
	menus.SetShadersHandler(func(dir string) {
		shadersMu.Lock()
		select {
		case <-shadersReadyCh:
		default:
		}
		shadersReadyCh <- dir
		shadersMu.Unlock()
	})
	menus.Connect()

	var (
		readyRep    chan preview.ControlResp
		waitRep     chan preview.ControlResp
		waitTimer   *time.Timer
		waitTick    <-chan time.Time
		updatesSeen int
	)
	sizeResp := func() preview.ControlResp {
		sz := vx.Size()
		barH := sz.YPixel
		if bar.Settings.Height.Px && bar.Settings.Height.Value > 0 {
			phys := int(math.Round(float64(bar.Settings.Height.Value) * scale.Factor()))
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
			Edge:         bar.Settings.Edge,
			MarginTop:    bar.Settings.Margin.Top,
			MarginBottom: bar.Settings.Margin.Bottom,
		}
	}
	maybeReplyReady := func() {
		if readyRep == nil {
			return
		}
		sz := vx.Size()
		if sz.XPixel > 0 && sz.YPixel > 0 && updatesSeen > 0 {
			readyRep <- sizeResp()
			readyRep = nil
		}
	}
	synthHitPos := func(modName, region string) (col, xPx, yPx int, ok bool) {
		side, idx, found := engine.FindSlot(modName)
		if !found {
			// also allow targeting a group by its configured id:
			sz := vx.Size()
			cw := 1
			if sz.Cols > 0 {
				cw = max(sz.XPixel/sz.Cols, 1)
			}
			for _, g := range bar.Groups {
				if g.Name != "" && g.Name == modName {
					if gx0, gx1, gok := lay.GroupSpanPx(g.ID, cw); gok {
						midX := (gx0 + gx1) / 2
						return midX / cw, midX, max(sz.YPixel/2, 1), true
					}
				}
			}
			return 0, 0, 0, false
		}
		c0, c1, ok := lay.Span(tui.Hit{Side: int(side), Index: idx, Region: region})
		if !ok && region == "" {
			for c := range w {
				if h, hitOK := lay.HitAt(c, true); hitOK && h.Side == int(side) && h.Index == idx {
					c0, c1, ok = c, c+1, true
					break
				}
			}
		}
		if !ok {
			return 0, 0, 0, false
		}
		sz := vx.Size()
		col = (c0 + c1 - 1) / 2
		cw := 1
		if sz.Cols > 0 {
			cw = max(sz.XPixel/sz.Cols, 1)
		}
		return col, col*cw + cw/2, max(sz.YPixel/2, 1), true
	}

	for {
		if pending != nil {
			ev := pending
			pending = nil
			if handleScreen(ev) {
				return 0
			}
			continue
		}

		select {
		case ev := <-screenEvents:
			if handleScreen(ev) {
				return 0
			}
			maybeReplyReady()

		case u := <-engine.Updates():
			lay.SetSnapshot(int(u.Side), u.Index, u.Levels)
			updatesSeen++
			// Coalesce whatever else is already queued before rendering.
			for {
				select {
				case u = <-engine.Updates():
					lay.SetSnapshot(int(u.Side), u.Index, u.Levels)
					updatesSeen++
					continue
				default:
				}
				break
			}
			render()
			tooltips.onRefresh(max(vx.Size().YPixel/2, 1), cellWidthPx(), lay, bar, time.Now())
			armTooltipTimer(time.Now())
			maybeReplyReady()

		case s := <-userSignals:
			log.Debug().Msgf("full render: %s", canonicalSignalName(s))
			fullResize()

		case resumeEv := <-resumeCh:
			log.Info().Msgf("waking from suspend (%s)", resumeEv.Source)
			engine.Wake()
			fullResize()

		case <-reloadCh:
			nf, nIssues := config.Read(configPath())
			newBar, ci := config.Compile(nf.For(output))
			nIssues = append(nIssues, ci...)
			for _, issue := range nIssues {
				log.Warn().Msgf("config: %s", issue.Error())
			}
			strict := newBar.Settings.Strict || strictEnv
			if nIssues.Fatal() || (strict && len(nIssues) > 0) {
				log.Warn().Msg("config: reload rejected, keeping previous configuration")
				continue
			}
			log.Info().Msg("config: reloading")
			prevSettings := bar.Settings
			bar = newBar
			themeVars.Store(&bar.Vars)
			applyBarPanelGeometry(kitty, prevSettings, bar.Settings)
			applyBarSurface(kitty, bar.Settings, fx.HasBg())
			applyBarSpacing(kitty, bar.Settings, vx.Size(), &lastVertPad)
			ptr.configure(*bar.Settings.HoverInMs, *bar.Settings.HoverOutMs, *bar.Settings.PressMs)
			springs.configure(*bar.Settings.SpringStiffness, *bar.Settings.SpringDamping)
			springs.reset()
			drawers.reset()
			if drawerTimer != nil {
				drawerTimer.Stop()
				drawerTimer, drawerTick = nil, nil
			}
			tooltips.reset()
			if tooltipTimer != nil {
				tooltipTimer.Stop()
				tooltipTimer, tooltipTick = nil, nil
			}
			barFx = map[string]*staticFxInst{}
			groupFx = map[int]map[string]*staticFxInst{}
			bgBackdropSynced = false
			menus.SetTheme(compileMenuTheme(bar.Settings.Menus))
			menus.SetBarGeometry(bar.Settings.Edge, bar.Settings.Margin.Top, bar.Settings.Margin.Bottom, bar.Settings.Margin.Left, bar.Settings.Margin.Right, barThicknessPx(bar.Settings))
			revFx, revOn = loadRevealEffect(fx, bar.Settings.FullscreenReveal.Effect, log)
			if layer, _ := revAnim.SyncEffect(revOn, bar.Settings.FullscreenReveal.Duration); layer != "" {
				setBarLayer(layer)
			}
			shaper.Configure(textrun.Options{
				KittyCmd:      bar.Settings.Kitty.Command,
				KittyConfig:   bar.Settings.Kitty.ConfigFile(),
				FontSize:      menus.PanelFontSize,
				Family:        kittyFontFamily(bar.Settings.Font),
				BaselineNudge: bar.Settings.Text.BaselineNudge,
				Notify:        func() { vx.PostEvent(vaxis.Redraw{}) },
			})
			engine.Reload(bar)
			lay.Configure(w, bar.Settings, bar.GapStyle)
			lay.SetSlotCounts(engine.SlotCounts())
			lay.SetSpacerSlots(engine.SpacerSlots())
			lay.SetSlotPriorities(engine.SlotPriorities())
			lay.SetGroups(bar.Groups, engine.SlotGroups())
			// Reseed the fresh slot tables with every runner's last
			// output: kept modules must not blank out until their next
			// event.
			engine.Snapshots(func(side core.Side, idx int, levels [][]module.Segment) {
				lay.SetSnapshot(int(side), idx, levels)
			})
			render()

		case s := <-engine.Restarts():
			engine.RestartSlot(s)

		case dir := <-shadersReadyCh:
			if dir == "" || (fx != nil && dir == curShaderDir) {
				continue
			}
			loadedFx, err := effects.Load(dir)
			if err == nil {
				err = kitty.ShaderEvent(effects.Event)
			}
			if err != nil {
				log.Warn().Msgf("shaders: live activation: %v", err)
				continue
			}
			fx = loadedFx
			curShaderDir = dir
			bindEffectTheme(fx)
			engine.ApplyEffects(fx)
			painter = effects.NewPainter(vx, fx)
			glowOn = fx.Has("glow")
			glowFx, _ = fx.New("glow")
			revFx, revOn = loadRevealEffect(fx, bar.Settings.FullscreenReveal.Effect, log)
			if layer, _ := revAnim.SyncEffect(revOn, bar.Settings.FullscreenReveal.Duration); layer != "" {
				setBarLayer(layer)
			}
			barFx = map[string]*staticFxInst{}
			groupFx = map[int]map[string]*staticFxInst{}
			bgBackdropSynced = false
			applyBarSurface(kitty, bar.Settings, fx.HasBg())
			render()

		case fsOn := <-fullscreenCh:
			if revAnim.SetFullscreen(fsOn, revOn, bar.Settings.FullscreenReveal.Duration) {
				render()
			}

		case rev := <-revealCh:
			now := time.Now()
			dur := bar.Settings.FullscreenReveal.Duration
			if rev.on {
				layer := revAnim.StartReveal(now, rev.origin, dur, revOn)
				if layer != "" {
					// buffer is already alpha=0 (or no shader effect): promote first, then refresh cells
					setBarLayer(layer)
				}
				if revOn && dur > 0 {
					render()
				}
			} else {
				layer := revAnim.StartHide(now, rev.origin, rev.snap, dur, revOn)
				if layer != "" {
					setBarLayer(layer)
				}
				if revOn {
					render()
				}
			}

		case call := <-ctlSrv.Calls():
			switch call.Req.Op {
			case "ready":
				sz := vx.Size()
				if sz.XPixel > 0 && sz.YPixel > 0 && updatesSeen > 0 {
					call.Reply <- sizeResp()
				} else {
					readyRep = call.Reply
				}
			case "info":
				call.Reply <- sizeResp()
			case "hover":
				col, xPx, yPx, ok := synthHitPos(call.Req.Module, call.Req.Region)
				if !ok {
					call.Reply <- preview.ControlResp{Error: fmt.Sprintf("module %q not found", call.Req.Module)}
					break
				}
				handleScreen(vaxis.Mouse{EventType: vaxis.EventMotion, Col: col, Row: 0, XPixel: xPx, YPixel: yPx})
				render()
				call.Reply <- sizeResp()
			case "press":
				col, xPx, yPx, ok := synthHitPos(call.Req.Module, call.Req.Region)
				if !ok {
					call.Reply <- preview.ControlResp{Error: fmt.Sprintf("module %q not found", call.Req.Module)}
					break
				}
				handleScreen(vaxis.Mouse{EventType: vaxis.EventMotion, Col: col, Row: 0, XPixel: xPx, YPixel: yPx})
				handleScreen(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseLeftButton, Col: col, Row: 0, XPixel: xPx, YPixel: yPx})
				render()
				call.Reply <- sizeResp()
			case "click":
				col, xPx, yPx, ok := synthHitPos(call.Req.Module, call.Req.Region)
				if !ok {
					call.Reply <- preview.ControlResp{Error: fmt.Sprintf("module %q not found", call.Req.Module)}
					break
				}
				handleScreen(vaxis.Mouse{EventType: vaxis.EventMotion, Col: col, Row: 0, XPixel: xPx, YPixel: yPx})
				handleScreen(vaxis.Mouse{EventType: vaxis.EventPress, Button: vaxis.MouseLeftButton, Col: col, Row: 0, XPixel: xPx, YPixel: yPx})
				handleScreen(vaxis.Mouse{EventType: vaxis.EventRelease, Button: vaxis.MouseLeftButton, Col: col, Row: 0, XPixel: xPx, YPixel: yPx})
				render()
				call.Reply <- sizeResp()
			case "leave":
				handleScreen(vaxis.Mouse{EventType: vaxis.EventLeave})
				render()
				call.Reply <- sizeResp()
			case "wait":
				d := time.Duration(max(call.Req.Ms, 1)) * time.Millisecond
				if waitTimer != nil {
					waitTimer.Stop()
				}
				waitTimer = time.NewTimer(d)
				waitTick = waitTimer.C
				waitRep = call.Reply
			case "quit":
				call.Reply <- preview.ControlResp{OK: true}
				return 0
			default:
				call.Reply <- preview.ControlResp{Error: "unknown op " + call.Req.Op}
			}

		case <-waitTick:
			waitTimer, waitTick = nil, nil
			render()
			if waitRep != nil {
				waitRep <- sizeResp()
				waitRep = nil
			}

		case <-drawerTick:
			drawerTimer, drawerTick = nil, nil
			now := time.Now()
			if drawers.expire(lay, now) {
				render()
			}
			armDrawerTimer(now)

		case <-tooltipTick:
			tooltipTimer, tooltipTick = nil, nil
			now := time.Now()
			tooltips.onTick(now, bar)
			armTooltipTimer(now)

		case <-frameTick:
			if revAnim.SuppressRender() {
				moving = false
			} else {
				render()
			}
			if !moving {
				frameTicker.Stop()
				frameTicker, frameTick = nil, nil
			}
		}
	}
}

// setTextCell hands the shaper the panel's cell in pixels. Everything it
// draws is measured off the cell, so this is what keeps a rasterised run the
// same size as the text beside it.
func setTextCell(sh *textrun.Shaper, size vaxis.Resize) {
	if size.Cols <= 0 || size.Rows <= 0 {
		return
	}
	sh.SetCellSize(size.XPixel/size.Cols, size.YPixel/size.Rows)
}

func mouseButtonName(ev vaxis.Mouse) string {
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

func updateMouseShape(vx *vaxis.Vaxis, render func(), target vaxis.MouseShape, old *vaxis.MouseShape) {
	if target == "" {
		target = vaxis.MouseShapeDefault
	}
	if *old == target {
		return
	}
	*old = target
	vx.SetMouseShape(target)
	// a full frame, not a bare vx.Render: vaxis deletes every graphic the
	// frame did not place again, so that would blank the icons
	render()
}

// newestMotion collapses a burst of pointer motion down to its latest event.
// With modes 1003 and 1016 both on, kitty reports every compositor pointer
// event, so a mouse polling at 1kHz wakes the bar a thousand times a second to
// say the pointer is still over the clock. Newest wins, so nothing about where
// the pointer actually is gets lost. The first event that is not motion is
// stashed for the next turn rather than dropped.
func newestMotion(ev vaxis.Mouse, q chan vaxis.Event, pending *vaxis.Event) vaxis.Mouse {
	for {
		select {
		case next := <-q:
			if m, ok := next.(vaxis.Mouse); ok && m.EventType == vaxis.EventMotion {
				ev = m
				continue
			}
			*pending = next
			return ev
		default:
			return ev
		}
	}
}
