// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package app

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/bar"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/core"
	"github.com/nekorg/pawbar/internal/draw/text"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/nekorg/pawbar/internal/services/power"
	"github.com/rs/zerolog"
)

const (
	// pollInterval is how often the supervisor re-reads the connected
	// outputs while nothing tells it about hotplug: no display server to
	// watch, or a query that failed.
	pollInterval = 2 * time.Second
	// respawnBase/respawnMax bound the backoff after a panel dies.
	respawnBase = time.Second
	respawnMax  = 30 * time.Second
	// steadyRun is how long a panel must survive before its failure count
	// resets: anything shorter is a crash loop, not a working bar.
	steadyRun = time.Minute
	// maxFails stops a hopeless respawn loop (a compositor that refuses
	// the layer surface, a broken kitty). Hotplug or a config change gives
	// that output another chance.
	maxFails = 10
	// shutdownGrace is how long children get to exit on their own after
	// a stop before they are abandoned.
	shutdownGrace = 3 * time.Second
	// fallbackAfter is how many consecutive failed monitor queries it
	// takes before the supervisor gives up on pinning and starts one
	// compositor-placed bar.
	fallbackAfter = 3
	// unpinned is the output key of that fallback bar.
	unpinned = ""
)

// label names an output in logs, including the unpinned fallback bar.
func label(output string) string {
	if output == unpinned {
		return "unpinned"
	}
	return output
}

// barPanel is one running bar and the output it was pinned to.
type barPanel struct {
	bar       *bar.Bar
	startedAt time.Time
	// done closes once the bar's loop is over and its panel closed.
	done chan struct{}
	// stopped marks a panel the supervisor itself asked to exit, so its
	// exit is not counted as a failure.
	stopped bool
}

// panelExit identifies the panel that exited, not just its output: a
// replacement may already be running by the time the event is handled.
type panelExit struct {
	output string
	bp     *barPanel
	err    error
}

// supervisor owns one bar per selected output: it starts them pinned to
// their monitor, restarts them when they die, and follows monitor hotplug
// and config changes.
type supervisor struct {
	log     zerolog.Logger
	cfgPath string
	// flagSel is the --output selection; when set it wins over the config
	// on every reload.
	flagSel *config.OutputSel
	sel     config.OutputSel

	running map[string]*barPanel
	fails   map[string]int
	retryAt map[string]time.Time
	// queryFails counts consecutive failed monitor queries, which is how
	// the supervisor decides to fall back to one unpinned panel.
	queryFails int

	exits chan panelExit

	// desk is what the bars share. nil in tests, which have no kitty.
	desk *desk

	// leash closes when sway replaces the bar it started, nil without one
	leash <-chan struct{}
	// exitWithoutMonitors ends the run when the compositor reports no
	// monitors, instead of idling until one appears.
	exitWithoutMonitors bool
	// quit is set once something has decided the run is over; run acts on
	// it at the top of its next turn.
	quit bool

	kitty config.KittySettings
	// kittyWatchStop ends the watch on kitty.conf and its includes
	kittyWatchStop chan struct{}
	// cfgFile is the latest parsed config, and cfgIssues what reading it
	// found, for the bars to compile their own section from.
	cfgFile   *config.File
	cfgIssues config.Issues
	// cfgBad says the last reload could not be read, so bars keep theirs
	cfgBad bool
	shared bar.Shared
	// font is bar.font, pinned on every kitty pawbar starts.
	font string
	// shaders is the kitty option loading pawbar's shader effects, nil
	// when they are off. Decided once per run.
	shaders []string
	// persist is whether the shader pipeline may use kitty's persist
	// texture, decided with shaders
	persist        bool
	shaderSettings config.Shaders
	pipelineDir    string
	shadersReadyCh <-chan shaderBuildResult

	// pauseOn is what savingCh watches for, see syncPause
	pauseOn        config.PauseAnimations
	savingCh       <-chan bool
	stopSaving     context.CancelFunc
	omittedEffects []string
	pendingEffects []string
	// effectsDir is where user .slang files are loaded from.
	effectsDir       string
	menus            menus.PoolSettings
	fullscreenReveal config.FullscreenReveal
	fsWatcher        *fullscreenWatcher
	// host is the instance every panel lives in. kitty itself starts with
	// the first panel.
	host *katnip.Host

	// Seams for tests, which have neither a compositor nor a kitty.
	listOutputs func() ([]string, error)
	startPanel  func(name string) (*barPanel, error)
}

func newSupervisor(log zerolog.Logger, cfgPath string, sel config.OutputSel, flagSel *config.OutputSel, f *config.File, issues config.Issues) *supervisor {
	b := f.Bar
	s := &supervisor{
		log:              log,
		cfgPath:          cfgPath,
		flagSel:          flagSel,
		sel:              sel,
		kitty:            b.Kitty,
		cfgFile:          f,
		cfgIssues:        issues,
		shaderSettings:   b.Shaders,
		effectsDir:       b.ResolveEffectsDir(cfgPath),
		font:             bar.KittyFontFamily(b.Font),
		menus:            menus.PoolSettings{Target: b.Menus.Target, Max: b.Menus.PoolMax()},
		fullscreenReveal: b.FullscreenReveal,
		running:          make(map[string]*barPanel),
		fails:            make(map[string]int),
		retryAt:          make(map[string]time.Time),
		exits:            make(chan panelExit, 4),
	}
	s.listOutputs = connectedOutputs
	s.startPanel = s.startBar
	return s
}

func (s *supervisor) barFor(output string) config.BarSettings {
	if s.cfgFile == nil {
		var b config.BarSettings
		return b
	}
	if output == "" {
		return s.cfgFile.Bar
	}
	return s.cfgFile.For(output).Bar
}

// run reconciles panels against the connected outputs until a signal
// arrives. It never exits on its own: a bar whose monitor was unplugged
// comes back when the monitor does.
func (s *supervisor) run() int {
	// give short-lived frame buffers room between collections.
	if _, set := os.LookupEnv("GOGC"); !set {
		debug.SetGCPercent(200)
	}

	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)

	// text needs harfbuzz, freetype and fontconfig; without them there is
	// no bar to show, so stop before kitty or any panel comes up
	if err := text.LoadLibraries(s.kitty.Command); err != nil {
		s.log.Error().Msgf("%v", err)
		return 1
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reloadCh, err := core.WatchConfig(ctx.Done(), s.cfgPath, s.log)
	if err != nil {
		s.log.Warn().Msgf("config: hot reload disabled: %v", err)
	}

	// the instance's -o are fixed when kitty starts, so the shaders are
	// decided first
	s.shaders = s.initShaders(ctx.Done())
	s.syncPause(ctx)
	// cached, and only the version is wanted: a missing slangc is not our problem here
	kittyInfo, _ := probeKitty(s.kitty.Command)
	ci, _ := kittyClickInterval(s.kitty)
	bar.SetClickInterval(ci)
	host, err := katnip.Start(hostOptions(s.kitty, kittyInfo.Version, s.font, s.shaders)...)
	if err != nil {
		s.log.Error().Msgf("kitty: %v", err)
		return 1
	}
	s.host = host
	x11 := kittyOnX11(s.kitty)
	if x11 {
		s.log.Error().Msg("menus: disabled, kitty is running on X11 where it cannot place menus reliably. clicks that open a menu do nothing, outside clicks and the fullscreen reveal strip are off too. tooltips still try. see https://pawbar.codelif.in/docs/faq#menus-do-nothing-on-x11")
	}
	s.desk = newDesk(s.log, host, s.menus, x11)
	s.desk.setPersist(s.persist)
	if s.pipelineDir != "" && s.shaders != nil {
		s.desk.setShadersDir(s.pipelineDir)
	}
	s.desk.setBarEdge(s.cfgFile.Bar.Layout.Edge)
	s.syncFullscreenReveal(s.fullscreenReveal)

	kittyCh := s.watchKittyConf(ctx.Done())
	var effectsCh <-chan struct{}
	if s.shaders != nil {
		effectsCh = watchEffects(ctx.Done(), s.effectsDir, s.log)
	}

	// watch before the first query, or a monitor can slip in between
	hotplug := s.watchOutputs(ctx)
	menusDue := make(chan struct{}, 1)
	s.desk.backoff.OnRetry(func(wait time.Duration) {
		// a dead panel is still being cleared away when this is called
		time.AfterFunc(max(wait, respawnBase), func() {
			select {
			case menusDue <- struct{}{}:
			default:
			}
		})
	})

	tick := time.NewTimer(pollInterval)
	defer tick.Stop()

	s.reconcile()

	for {
		if s.quit {
			s.shutdown()
			return 0
		}
		if wait, ok := s.nextPoll(hotplug != nil); ok {
			tick.Reset(wait)
		} else {
			tick.Stop()
		}
		select {
		case <-tick.C:
			if hotplug == nil {
				hotplug = s.watchOutputs(ctx)
			}
			s.reconcile()

		case _, ok := <-hotplug:
			if !ok {
				s.log.Debug().Msg("monitors: lost the hotplug watch, polling")
				hotplug = nil
			}
			monitor.Invalidate()
			s.reconcile()

		case <-menusDue:
			s.reconcile()

		case e := <-s.exits:
			s.handleExit(e)
			s.reconcile()

		case on, ok := <-s.savingCh:
			if !ok {
				s.savingCh = nil
				continue
			}
			effects.SetPaused(on)
			s.log.Info().Msgf("shaders: animations %s", map[bool]string{true: "paused", false: "running"}[on])

		case <-reloadCh:
			changed := s.reloadSelection()
			s.syncPause(ctx)
			for _, bp := range s.running {
				if bp.bar != nil && !s.cfgBad {
					bp.bar.Reload(s.cfgFile, s.cfgIssues)
				}
			}
			if changed {
				s.reconcile()
			}

		case <-kittyCh:
			// re-read first: the reload has bars re-apply what they inherit
			kittyCh = s.watchKittyConf(ctx.Done())
			s.reloadKitty()

		case res := <-s.shadersReadyCh:
			s.shadersReadyCh = nil
			if ov := s.applyBuildResult(res); ov != nil {
				s.shaders = ov
				effectsCh = watchEffects(ctx.Done(), s.effectsDir, s.log)
				if err := s.host.Reload(ov...); err != nil {
					s.log.Warn().Msgf("shaders: live load failed: %v", err)
					notify("pawbar: shader effects are off", err.Error())
					s.shaders = nil
					s.pipelineDir = ""
				} else {
					s.desk.setPersist(s.persist)
					s.desk.setShadersDir(s.pipelineDir)
					s.log.Info().Msg("shaders: activated live")
				}
			}

		case <-effectsCh:
			s.log.Info().Msgf("shaders: files in %s changed, restart pawbar to reload shaders", s.effectsDir)
			notify("pawbar: shaders changed", "restart pawbar to reload effects")

		case <-s.leash:
			s.log.Info().Msgf("sway let go of its bar, stopping %d bar(s)", len(s.running))
			s.shutdown()
			return 0

		case sig := <-sigs:
			s.log.Info().Msgf("received %s, stopping %d bar(s)", bar.SignalName(sig), len(s.running))
			s.shutdown()
			return 0
		}
	}
}

// syncPause follows bar.shaders.pause_animations.
func (s *supervisor) syncPause(ctx context.Context) {
	var on config.PauseAnimations
	// no shaders, nothing to pause
	if s.shaders != nil || s.shadersReadyCh != nil {
		on = s.shaderSettings.Val.PauseAnimations
	}
	if on == s.pauseOn {
		return
	}
	s.pauseOn = on
	if s.stopSaving != nil {
		s.stopSaving()
		s.stopSaving, s.savingCh = nil, nil
	}
	if !on.Battery && !on.PowerSaver {
		effects.SetPaused(on.Always)
		return
	}
	// what is on now stays until the watch has looked
	ctx, s.stopSaving = context.WithCancel(ctx)
	s.savingCh = power.Watch(ctx, power.When{Battery: on.Battery, Saver: on.PowerSaver})
}

// watchOutputs returns nil when there is nothing to watch.
func (s *supervisor) watchOutputs(ctx context.Context) <-chan struct{} {
	ch, err := outputs.Watch(ctx)
	if err != nil {
		s.log.Debug().Msgf("monitors: cannot watch for hotplug, polling: %v", err)
		return nil
	}
	return ch
}

// nextPoll is how long until something needs a reconcile that no event will
// ask for: a respawn coming due, or everything when hotplug is not watched.
func (s *supervisor) nextPoll(watched bool) (time.Duration, bool) {
	if !watched || s.queryFails > 0 {
		return pollInterval, true
	}
	var due time.Time
	for name, at := range s.retryAt {
		if s.running[name] != nil || s.fails[name] >= maxFails || !s.sel.Matches(name) {
			continue
		}
		if due.IsZero() || at.Before(due) {
			due = at
		}
	}
	if due.IsZero() {
		return 0, false
	}
	return max(time.Until(due), 10*time.Millisecond), true
}

// reloadSelection re-reads the config after a change and reports whether the
// output selection moved. Bars that stay selected reload their own section.
func (s *supervisor) reloadSelection() bool {
	f, issues := ReadConfig(s.cfgPath)
	for _, issue := range issues {
		s.log.Warn().Msgf("config: %s", issue.Error())
	}
	if issues.Fatal() {
		s.log.Warn().Msg("config: reload rejected, keeping the previous configuration")
		s.cfgBad = true
		return false
	}
	s.cfgBad = false
	s.cfgFile = f
	s.cfgIssues = issues
	if s.desk != nil {
		s.desk.setBarEdge(f.Bar.Layout.Edge)
		s.desk.backoff.Reset()
	}
	fixed := f.Bar.Shaders
	fixed.Val.PauseAnimations = s.shaderSettings.Val.PauseAnimations
	restart := !fixed.Equal(s.shaderSettings)
	s.shaderSettings = f.Bar.Shaders
	if restart {
		s.log.Info().Msg("config: bar.shaders changed, restart pawbar for it to apply")
	}
	s.reportPendingEffects()
	if dir := f.Bar.ResolveEffectsDir(s.cfgPath); dir != s.effectsDir {
		s.effectsDir = dir
		s.log.Info().Msgf("config: bar.shaders.effects_dir is now %s, restart pawbar for it to apply", dir)
	}
	if !f.Bar.FullscreenReveal.Equal(s.fullscreenReveal) {
		s.syncFullscreenReveal(f.Bar.FullscreenReveal)
	}
	if s.flagSel != nil {
		return false // --output pins the selection for this run
	}
	if f.Bar.Outputs.String() == s.sel.String() {
		return false
	}
	s.log.Info().Msgf("config: output selection is now %s", f.Bar.Outputs)
	s.sel = f.Bar.Outputs
	// A newly selected output deserves a clean slate.
	clear(s.fails)
	clear(s.retryAt)
	return true
}

// reconcile brings the running panels in line with the connected outputs
// and the current selection.
func (s *supervisor) reconcile() {
	connected, err := s.listOutputs()
	if err != nil {
		s.queryFails++
		s.log.Debug().Msgf("monitors: query failed (%v); keeping the current panels", err)
		// Without a monitor list there is nothing to pin a bar to. Rather
		// than leave the user with no bar at all, fall back to a single
		// unpinned panel and let the compositor place it, as pawbar did
		// before it knew about monitors.
		if s.queryFails >= fallbackAfter && len(s.running) == 0 {
			s.log.Warn().Msgf("monitors: unavailable (%v); starting one unpinned bar", err)
			s.spawn(unpinned)
			s.setOutputs([]string{unpinned})
		}
		return
	}
	s.queryFails = 0

	// No monitors at all is the one thing that cannot come right on its
	// own here, so it is the one thing worth leaving over. A failed query
	// is not it: that is a compositor pawbar cannot reach, and it falls
	// back to an unpinned bar above.
	if len(connected) == 0 && s.exitWithoutMonitors {
		s.log.Info().Msg("monitors: none connected, exiting as asked")
		s.quit = true
		return
	}

	// A working monitor list supersedes the fallback bar.
	if bp := s.running[unpinned]; bp != nil {
		s.log.Info().Msg("monitors: available again, restarting the bar pinned to its output")
		s.stop(unpinned, bp)
	}

	// A monitor that is not there has no history worth keeping: whatever
	// went wrong with its bar, a returning monitor gets a clean slate.
	for name := range s.fails {
		if !slices.Contains(connected, name) {
			delete(s.fails, name)
			delete(s.retryAt, name)
		}
	}

	for name, bp := range s.running {
		if slices.Contains(connected, name) && s.sel.Matches(name) {
			continue
		}
		if !slices.Contains(connected, name) {
			s.log.Info().Msgf("%s: monitor disconnected, waiting for it to come back", name)
		} else {
			s.log.Info().Msgf("%s: no longer selected, stopping its bar", name)
		}
		s.stop(name, bp)
	}

	now := time.Now()
	for _, name := range connected {
		if !s.sel.Matches(name) || s.running[name] != nil {
			continue
		}
		if s.fails[name] >= maxFails {
			continue
		}
		if at, ok := s.retryAt[name]; ok && now.Before(at) {
			continue
		}
		s.spawn(name)
	}

	// The pool follows the bars: a spare is pinned to its output and
	// carries the geometry and scale that output had when it warmed.
	bars := make([]string, 0, len(s.running))
	for _, name := range connected {
		if s.running[name] != nil {
			bars = append(bars, name)
		}
	}
	s.setOutputs(bars)
}

func (s *supervisor) setOutputs(bars []string) {
	if s.desk != nil {
		s.desk.setOutputs(bars)
	}
}

// spawn starts the bar for one output.
func (s *supervisor) spawn(name string) {
	bp, err := s.startPanel(name)
	if err != nil {
		s.log.Error().Msgf("%s: cannot start panel: %v", label(name), err)
		s.failed(name)
		return
	}
	s.log.Info().Msgf("%s: bar started", label(name))
	s.running[name] = bp
}

// startBar opens the bar's panel pinned to its output and runs the bar on
// its own goroutine. A bar that panics is one bar that failed: it is backed
// off and restarted like any other, and the rest keep running.
func (s *supervisor) startBar(name string) (*barPanel, error) {
	p, err := s.host.Open(bar.Options(name, s.barFor(name))...)
	if err != nil {
		return nil, err
	}
	log := s.log.With().Str("output", label(name)).Logger()
	b := bar.New(name, log, s.shared, p, s.desk, s.cfgFile, s.cfgIssues)
	bp := &barPanel{bar: b, startedAt: time.Now(), done: make(chan struct{})}
	go func() {
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Error().Str("stack", string(debug.Stack())).Msgf("bar panicked: %v", r)
					err = fmt.Errorf("panic: %v", r)
				}
			}()
			if code := b.Run(); code != 0 {
				err = fmt.Errorf("exit status %d", code)
			}
		}()
		b.Close()
		close(bp.done)
		s.exits <- panelExit{output: name, bp: bp, err: err}
	}()
	return bp, nil
}

// reloadKitty rereads kitty.conf. pawbar turns kitty's own auto reload off,
// because a reload resets what the bars and catchers set at runtime, and
// only pawbar knows to put that back.
// watchKittyConf reads kitty.conf for what panels inherit and follows every
// file it pulled in, replacing the last watch.
func (s *supervisor) watchKittyConf(done <-chan struct{}) <-chan struct{} {
	conf := readKittyConf(s.kitty)
	bar.SetKittyOpacity(conf.opacity())
	if s.kittyWatchStop != nil {
		close(s.kittyWatchStop)
		s.kittyWatchStop = nil
	}
	if len(conf.files) == 0 {
		return nil
	}
	stop := make(chan struct{})
	both := make(chan struct{})
	go func() {
		select {
		case <-done:
		case <-stop:
		}
		close(both)
	}()
	ch, err := core.WatchFiles(both, conf.files, s.log)
	if err != nil {
		close(stop)
		s.log.Debug().Msgf("kitty: not following %s: %v", conf.files[0], err)
		return nil
	}
	s.kittyWatchStop = stop
	return ch
}

func (s *supervisor) reloadKitty() {
	if err := s.host.Reload(s.shaders...); err != nil {
		s.log.Warn().Msgf("kitty: reloading the config: %v", err)
		return
	}
	s.log.Info().Msg("kitty: config reloaded")
	for _, bp := range s.running {
		if bp.bar != nil {
			bp.bar.KittyReloaded()
		}
	}
	s.desk.reloaded()
}

// stop asks a panel to exit and forgets it; its exit event is recognised
// as ours by identity and ignored.
func (s *supervisor) stop(name string, bp *barPanel) {
	bp.stopped = true
	delete(s.running, name)
	if bp.bar != nil {
		bp.bar.Stop()
	}
}

func (s *supervisor) handleExit(e panelExit) {
	if e.bp.stopped {
		return // the supervisor asked for this one
	}
	if s.running[e.output] == e.bp {
		delete(s.running, e.output)
	}

	// A panel that ran for a while and then died is not a crash loop.
	if time.Since(e.bp.startedAt) > steadyRun {
		delete(s.fails, e.output)
	}

	if e.err == nil {
		s.log.Info().Msgf("%s: bar exited", label(e.output))
	} else {
		s.log.Warn().Msgf("%s: bar exited: %v", label(e.output), e.err)
	}
	s.failed(e.output)
}

// failed records a failed panel and schedules the next attempt.
func (s *supervisor) failed(name string) {
	s.fails[name]++
	if s.fails[name] >= maxFails {
		s.log.Error().Msgf("%s: giving up after %d failed starts; plug the monitor back in or edit the config to retry",
			label(name), s.fails[name])
		return
	}
	backoff := min(respawnBase<<(s.fails[name]-1), respawnMax)
	s.retryAt[name] = time.Now().Add(backoff)
	s.log.Debug().Msgf("%s: retrying in %v", label(name), backoff)
}

func (s *supervisor) syncFullscreenReveal(cfg config.FullscreenReveal) {
	s.fullscreenReveal = cfg
	if s.desk == nil {
		return
	}
	if !cfg.On {
		s.fsWatcher.stop()
		s.fsWatcher = nil
		s.desk.setFullscreenReveal(cfg, false)
		return
	}
	if s.fsWatcher == nil {
		w, wmAware := startFullscreenWatcher(s.log, s.desk.setFullscreenOutputs)
		s.fsWatcher = w
		s.desk.setFullscreenReveal(cfg, wmAware)
		if wmAware {
			s.log.Debug().Msg("fullscreen: reveal enabled (wm ipc)")
		} else {
			s.log.Debug().Msg("fullscreen: reveal enabled (pointer fallback)")
		}
		return
	}
	s.desk.setFullscreenReveal(cfg, true)
}

// shutdown stops every bar, then the desk, then kitty. Bars go first so
// their menus close before the pool that lent the panels goes away.
func (s *supervisor) shutdown() {
	s.fsWatcher.stop()
	s.fsWatcher = nil

	panels := make([]*barPanel, 0, len(s.running))
	for name, bp := range s.running {
		s.stop(name, bp)
		panels = append(panels, bp)
	}
	deadline := time.After(shutdownGrace)
wait:
	for _, bp := range panels {
		select {
		case <-bp.done:
		case <-deadline:
			s.log.Warn().Msg("bars did not stop in time, closing kitty under them")
			break wait
		}
	}
	plugins.Close()
	if s.desk != nil {
		s.desk.stop()
	}
	if s.host != nil {
		if err := s.host.Shutdown(); err != nil {
			s.log.Debug().Msgf("kitty: shutting down: %v", err)
		}
	}
}

// connectedOutputs returns the names of the connected monitors, ordered
// left to right so bars come up in a predictable order.
func connectedOutputs() ([]string, error) {
	monitors, err := outputs.GetMonitors()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(monitors, func(a, b outputs.Monitor) int {
		if a.X != b.X {
			return a.X - b.X
		}
		return strings.Compare(a.Name, b.Name)
	})
	names := make([]string, 0, len(monitors))
	for _, m := range monitors {
		if m.Name != "" {
			names = append(names, m.Name)
		}
	}
	return names, nil
}
