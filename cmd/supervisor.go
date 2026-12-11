// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"context"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/codelif/outputs"
	"github.com/nekorg/katnip"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/core"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/logging"
	"github.com/nekorg/pawbar/internal/monitor"
	"github.com/nekorg/pawbar/internal/preview"
	"github.com/nekorg/pawbar/pkg/menus"
	"github.com/rs/zerolog"
)

const (
	// pollInterval is how often the supervisor re-reads the connected
	// outputs. Monitor hotplug is the only thing it can miss, and a couple
	// of seconds to notice a plugged-in screen is imperceptible.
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
	// SIGINT before they are killed.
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

// barPanel is one running kitty panel and the output it was pinned to.
type barPanel struct {
	panel     *katnip.Panel
	startedAt time.Time
	// done closes once the panel process has been reaped.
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

// supervisor owns one kitty panel per selected output: it spawns them
// pinned to their monitor, restarts them when they die, and follows
// monitor hotplug and config changes.
type supervisor struct {
	log zerolog.Logger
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

	// panels serves menu panels to the bars; nil when the socket could not
	// be opened, which leaves each bar spawning its own.
	panels *panelBroker

	// exitWithoutMonitors ends the run when the compositor reports no
	// monitors, instead of idling until one appears.
	exitWithoutMonitors bool
	// quit is set once something has decided the run is over; run acts on
	// it at the top of its next turn.
	quit bool

	// kitty decides whether panels share one kitty process, menus how many
	// of them are kept warm.
	kitty config.KittySettings
	// cfgFile is the latest parsed config, for per-output bar geometry at spawn time.
	cfgFile *config.File
	// font is bar.font, pinned on every kitty pawbar starts.
	font string
	// shaders is the kitty option loading pawbar's shader effects, nil
	// when they are off. Decided once per run.
	shaders []string
	// persist is whether the shader pipeline may use kitty's persist
	// texture, decided with shaders
	persist        bool
	shaderSettings config.ShaderSettings
	pipelineDir    string
	shadersReadyCh <-chan shaderBuildResult
	omittedEffects []string
	pendingEffects []string
	// effectsDir is where user .slang files are loaded from.
	effectsDir       string
	menus            menus.PoolSettings
	fullscreenReveal config.FullscreenRevealSettings
	fsWatcher        *fullscreenWatcher
	// host is the shared instance every panel lives in, nil when panels
	// get a process each or when the instance has yet to come up.
	host *katnip.Host
	// hostFails/hostRetryAt back off a host that will not start, the same
	// way a panel that will not start is backed off.
	hostFails   int
	hostRetryAt time.Time
	// hostExits carries the shared instance's death.
	hostExits chan struct{}

	// Seams for tests, which have neither a compositor nor a kitty.
	listOutputs func() ([]string, error)
	startPanel  func(name string) (*barPanel, error)
}

func newSupervisor(log zerolog.Logger, sel config.OutputSel, flagSel *config.OutputSel, f *config.File) *supervisor {
	bar := f.Bar
	s := &supervisor{
		log:              log,
		flagSel:          flagSel,
		sel:              sel,
		kitty:            bar.Kitty,
		cfgFile:          f,
		shaderSettings:   bar.Shaders,
		effectsDir:       bar.ResolveEffectsDir(configPath()),
		font:             kittyFontFamily(bar.Font),
		menus:            menus.PoolSettings{Target: bar.Menus.Target, Max: bar.Menus.PoolMax()},
		fullscreenReveal: bar.FullscreenReveal,
		running:          make(map[string]*barPanel),
		fails:            make(map[string]int),
		retryAt:          make(map[string]time.Time),
		exits:            make(chan panelExit, 4),
		hostExits:        make(chan struct{}, 1),
	}
	s.listOutputs = connectedOutputs
	s.startPanel = s.startKitty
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
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reloadCh, err := core.WatchConfig(ctx.Done(), configPath(), s.log)
	if err != nil {
		s.log.Warn().Msgf("config: hot reload of the output selection disabled: %v", err)
	}

	// There is no instance yet: the first bar brings it up. Until then the
	// pool has nowhere to put a spare, which is what a nil spawner means.
	s.panels = startBroker(s.log, s.kitty.Shared(), s.kitty.Command, s.menus)
	if s.cfgFile != nil {
		s.panels.setBarEdge(s.cfgFile.Bar.Edge)
	}
	s.syncFullscreenReveal(s.fullscreenReveal)
	s.shaders = s.initShaders(ctx.Done())
	var effectsCh <-chan struct{}
	if s.shaders != nil {
		effectsCh = watchEffects(ctx.Done(), s.effectsDir, s.log)
	}

	tick := time.NewTicker(pollInterval)
	defer tick.Stop()

	s.reconcile()

	for {
		if s.quit {
			s.shutdown()
			return 0
		}
		select {
		case <-tick.C:
			s.reconcile()

		case e := <-s.exits:
			s.handleExit(e)
			s.reconcile()

		case <-s.hostExits:
			s.dropHost()
			s.reconcile()

		case <-reloadCh:
			if s.reloadSelection() {
				s.reconcile()
			}

		case res := <-s.shadersReadyCh:
			s.shadersReadyCh = nil
			if ov := s.applyBuildResult(res); ov != nil {
				s.shaders = ov
				effectsCh = watchEffects(ctx.Done(), s.effectsDir, s.log)
				if s.host != nil {
					if err := s.host.LoadConfig(ov...); err != nil {
						s.log.Warn().Msgf("shaders: live load failed: %v", err)
						notify("pawbar: shader effects are off", err.Error())
						s.shaders = nil
						s.pipelineDir = ""
					} else {
						s.panels.rehost(s.host, s.persist, s.menuEnv()...)
						s.panels.setShadersDir(s.pipelineDir)
						s.log.Info().Msg("shaders: activated live")
					}
				}
			}

		case <-effectsCh:
			s.log.Info().Msgf("shaders: files in %s changed, restart pawbar to reload shaders", s.effectsDir)
			notify("pawbar: shaders changed", "restart pawbar to reload effects")

		case sig := <-sigs:
			s.log.Info().Msgf("received %s, stopping %d panel(s)", canonicalSignalName(sig), len(s.running))
			s.shutdown()
			return 0
		}
	}
}

// startHost brings up the shared instance with cfg as its first panel. kitty
// lives as long as it has a window, so the instance is exactly as long-lived
// as the bars and menus in it: the first bar pays for it, and every panel
// after that is a cheap window.
func (s *supervisor) startHost(cfg katnip.Config) (*katnip.Panel, error) {
	host, first, err := katnip.Spawn(hostConfig(s.kitty, s.font, s.shaders), "pawbar", cfg)
	if err != nil {
		s.hostFails++
		backoff := min(respawnBase<<(s.hostFails-1), respawnMax)
		s.hostRetryAt = time.Now().Add(backoff)
		s.log.Error().Msgf("kitty: cannot start the shared instance (%v); retrying in %v", err, backoff)
		return nil, err
	}
	s.hostFails = 0
	s.host = host
	s.log.Info().Msgf("kitty: shared instance up on %s", host.Socket())

	go func() {
		<-host.Done()
		select {
		case s.hostExits <- struct{}{}:
		default:
		}
	}()

	// The pool had nowhere to put a spare until now.
	s.panels.rehost(s.host, s.persist, s.menuEnv()...)
	return first, nil
}

func (s *supervisor) menuEnv() []string {
	var env []string
	if s.shaders != nil {
		env = append(env, effects.Env+"="+s.pipelineDir)
	}
	if v := os.Getenv(config.KittyCmdEnv); v != "" {
		env = append(env, config.KittyCmdEnv+"="+v)
	}
	return env
}

// dropHost forgets an instance that died. Every panel went with it, so they
// are all marked as gone on purpose: their exits are not failures of their
// own and must not count against them. The next bar starts a new instance.
func (s *supervisor) dropHost() {
	if s.host == nil {
		return
	}
	s.log.Warn().Msg("kitty: the shared instance exited, taking every panel with it")
	s.closeHost()
}

// closeHost tears the instance down and suspends the pool with it.
func (s *supervisor) closeHost() {
	for name, bp := range s.running {
		bp.stopped = true
		delete(s.running, name)
	}
	s.host.Close()
	s.host = nil
	s.panels.rehost(nil, false)
}

// reloadSelection re-reads bar.outputs after a config change. Panels that
// stay selected are left alone; each one hot-reloads its own section.
func (s *supervisor) reloadSelection() bool {
	f, issues := config.Read(configPath())
	if issues.Fatal() {
		s.log.Warn().Msg("config: unreadable, keeping the current output selection")
		return false
	}
	s.cfgFile = f
	s.panels.setBarEdge(f.Bar.Edge)
	if !f.Bar.Shaders.Equal(s.shaderSettings) {
		s.shaderSettings = f.Bar.Shaders
		s.log.Info().Msg("config: bar.shaders changed, restart pawbar for it to apply")
	}
	s.reportPendingEffects()
	if dir := f.Bar.ResolveEffectsDir(configPath()); dir != s.effectsDir {
		s.effectsDir = dir
		s.log.Info().Msgf("config: bar.effects_dir is now %s, restart pawbar for it to apply", dir)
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
	if s.kitty.Shared() && s.host == nil && time.Now().Before(s.hostRetryAt) {
		return // the instance is backing off; the next bar brings it up
	}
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
			s.panels.setOutputs([]string{unpinned})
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
	s.panels.setOutputs(bars)

	// Nothing is left to hold the instance open, and nothing left for it to
	// do. Close it rather than wait for it to work that out, and let the
	// next bar start a fresh one.
	if s.host != nil && len(s.running) == 0 {
		s.log.Info().Msg("kitty: no bars left, closing the shared instance")
		s.closeHost()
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

// startKitty launches the panel, pinned to its output both in kitty
// (--output-name) and in the panel process's environment, and wires up its
// log stream and reaper. It goes into the shared instance, starting it when
// this is the first bar, and gets a kitty process of its own otherwise.
func (s *supervisor) startKitty(name string) (*barPanel, error) {
	cfg := barPanelConfig(name, s.barFor(name))
	cfg.Env = monitor.WithOutput(nil, name)
	if s.shaders != nil {
		cfg.Env = append(cfg.Env, effects.Env+"="+s.pipelineDir)
	}
	if v := os.Getenv(preview.FixtureEnv); v != "" {
		cfg.Env = append(cfg.Env, preview.FixtureEnv+"="+v)
	}
	if v := os.Getenv(preview.ControlEnv); v != "" {
		cfg.Env = append(cfg.Env, preview.ControlEnv+"="+v)
	}
	if v := os.Getenv(config.KittyCmdEnv); v != "" {
		cfg.Env = append(cfg.Env, config.KittyCmdEnv+"="+v)
	}

	var (
		p   *katnip.Panel
		err error
	)
	switch {
	case !s.kitty.Shared():
		cfg.KittyCmd = s.kitty.Command
		cfg.KittyOverrides = append(append(fontOverride(s.font), menus.PanelOverrides...), s.shaders...)
		p = katnip.NewPanel("pawbar", cfg)
		err = p.Start()
	case s.host != nil:
		p = s.host.NewPanel("pawbar", cfg)
		err = p.Start()
	default:
		p, err = s.startHost(cfg)
	}
	if err != nil {
		return nil, err
	}
	bp := &barPanel{panel: p, startedAt: time.Now(), done: make(chan struct{})}

	logging.Go("supervisor.pump."+name, func() { pump(p.Reader()) })
	go func() {
		err := p.Wait()
		close(bp.done)
		s.exits <- panelExit{output: name, bp: bp, err: err}
	}()
	return bp, nil
}

// stop asks a panel to exit and forgets it; its exit event is recognised
// as ours by identity and ignored.
func (s *supervisor) stop(name string, bp *barPanel) {
	bp.stopped = true
	delete(s.running, name)
	if bp.panel == nil {
		return
	}
	if err := bp.panel.Stop(); err != nil {
		s.log.Debug().Msgf("%s: stopping panel: %v", label(name), err)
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

func (s *supervisor) syncFullscreenReveal(cfg config.FullscreenRevealSettings) {
	s.fullscreenReveal = cfg
	if !cfg.Enabled {
		s.fsWatcher.stop()
		s.fsWatcher = nil
		s.panels.setFullscreenReveal(cfg, false)
		return
	}
	if s.fsWatcher == nil {
		w, wmAware := startFullscreenWatcher(s.log, s.panels.setFullscreenOutputs)
		s.fsWatcher = w
		s.panels.setFullscreenReveal(cfg, wmAware)
		if wmAware {
			s.log.Debug().Msg("fullscreen: reveal enabled (wm ipc)")
		} else {
			s.log.Debug().Msg("fullscreen: reveal enabled (pointer fallback)")
		}
		return
	}
	s.panels.setFullscreenReveal(cfg, true)
}

// shutdown asks every panel to exit, then kills whatever is left. kitty is
// started with Pdeathsig, so worst case a panel dies with the supervisor.
func (s *supervisor) shutdown() {
	s.fsWatcher.stop()
	s.fsWatcher = nil
	// Menu panels are windows in the instance too, so the pool goes first;
	// the instance goes last, since closing it takes every panel with it and
	// would turn an orderly exit into a kill.
	s.panels.stop()
	if s.host != nil {
		defer func() {
			s.host.Close()
			s.host = nil
		}()
	}

	panels := make([]*barPanel, 0, len(s.running))
	for name, bp := range s.running {
		s.stop(name, bp)
		panels = append(panels, bp)
	}
	deadline := time.After(shutdownGrace)
	for _, bp := range panels {
		select {
		case <-bp.done:
		case <-deadline:
			s.log.Warn().Msg("panels did not exit in time, killing them")
			for _, bp := range panels {
				if bp.panel != nil {
					_ = bp.panel.Kill()
				}
			}
			return
		}
	}
}

// pump forwards a panel's log stream to stdout. Each panel tags its own
// lines with its output, so several bars stay tellable apart here and in
// the shared log file.
//
// The stream never ends (it is a shared-memory ring the panel process
// writes into), so this goroutine outlives the panel it was started for.
// That costs one katnip stream buffer per spawn, which is why respawns are
// backed off and capped.
func pump(r io.Reader) {
	if r == nil {
		return
	}
	_, _ = io.Copy(os.Stdout, r)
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
