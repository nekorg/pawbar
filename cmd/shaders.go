package cmd

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/nekorg/katnip/shader"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/rs/zerolog"
)

// seams for tests
var (
	probeKitty = func(kittyCmd string) (shader.Kitty, error) {
		return shader.ProbeCached(effectsCache(), kittyCmd)
	}
	installEffects  = effects.Install
	warmEffectCache = effects.WarmCache
	prewarmKitty    = shader.PrewarmKitty
	binStamp        = shader.BinStamp
	notify          = func(summary, body string) {
		cmd := exec.Command("notify-send", "-a", "pawbar", summary, body)
		if cmd.Start() == nil {
			go cmd.Wait()
		}
	}
)

// PersistEnv forces kitty's persist texture on (1) or off (0), for kittys
// built from master or patched by a distro, which still report the version
// before the fix.
const PersistEnv = "PAWBAR_KITTY_PERSIST"

// shaderProblem says why shader effects cannot run, in words for the user,
// nil when they can, and whether kitty sizes persist to each OS window.
func shaderProblem(k config.KittySettings) (persist bool, err error) {
	info, err := probeKitty(k.Command)
	switch {
	case err == nil:
		return info.PersistPerWindow(), nil
	case errors.Is(err, shader.ErrNoSlangc):
		return false, errors.New("slangc not found, install shader-slang (or set SLANGC)")
	case errors.Is(err, shader.ErrOldKitty):
		return false, err
	default:
		return false, errors.New("cannot check kitty: " + err.Error())
	}
}

// persistOverride is what PersistEnv says, ok false when it says nothing
// pawbar understands
func persistOverride() (on, ok bool, err error) {
	switch v := os.Getenv(PersistEnv); v {
	case "":
		return false, false, nil
	case "1":
		return true, true, nil
	case "0":
		return false, true, nil
	default:
		return false, false, fmt.Errorf("%s=%q, want 1 or 0", PersistEnv, v)
	}
}

const startupStampFile = "startup.json"

type shaderStamp struct {
	Persist  bool     `json:"persist"`
	Override string   `json:"override"`
	Warnings []string `json:"warnings,omitempty"`
	BadNames []string `json:"bad_names,omitempty"`
}

func shaderBinStamps(kittyCmd string) (kStamp, sStamp string) {
	if kittyCmd == "" {
		kittyCmd = "kitty"
	}
	kStamp, _ = binStamp(kittyCmd)
	slangc := shader.Slangc()
	if sBin, err := binStamp(slangc[0]); err == nil && sBin != "" {
		sStamp = sBin + "\x00" + strings.Join(slangc, "\x00")
	}
	return kStamp, sStamp
}

func loadShaderStamp(cacheDir string) (shaderStamp, bool) {
	b, err := os.ReadFile(filepath.Join(cacheDir, startupStampFile))
	if err != nil {
		return shaderStamp{}, false
	}
	var st shaderStamp
	if json.Unmarshal(b, &st) != nil {
		return shaderStamp{}, false
	}
	return st, true
}

func saveShaderStamp(cacheDir string, st shaderStamp) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return
	}
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(cacheDir, ".startup-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(name)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return
	}
	_ = os.Rename(name, filepath.Join(cacheDir, startupStampFile))
}

type shaderPlan struct {
	list         []effects.Effect
	omitted      []effects.Effect
	omittedNames []string
	dprobs       []effects.Problem
	pOn, pSet    bool
	cDir, sDir   string
	kStamp       string
	sStamp       string
}

type shaderBuildResult struct {
	override    string
	pipelineDir string
	persist     bool
	warnings    []string
	badNames    []string
	prewarmErr  error
	err         error
}

func planShadersFor(cfg *config.File, effectsDir, kittyCmd string, compileAll bool) (shaderPlan, error) {
	user, dprobs := effects.Discover(effectsDir)
	list := effects.Merge(effects.Builtins(), user)
	var omitted []effects.Effect
	var omittedNames []string
	if !compileAll {
		required := cfg.RequiredEffects()
		kept := make([]effects.Effect, 0, len(list))
		for _, effect := range list {
			if required[effect.Name] {
				kept = append(kept, effect)
			} else {
				omitted = append(omitted, effect)
				omittedNames = append(omittedNames, effect.Name)
			}
		}
		list = kept
		slices.Sort(omittedNames)
	}
	pOn, pSet, pErr := persistOverride()
	cDir := effectsCache()
	kStamp, sStamp := shaderBinStamps(kittyCmd)
	inputs := effects.InputHash(list, omittedNames)
	pEnv := ""
	if pSet {
		if pOn {
			pEnv = "1"
		} else {
			pEnv = "0"
		}
	}
	key := sha256.Sum256(fmt.Appendf(nil, "%q %q %q %q %q", inputs, kittyCmd, kStamp, sStamp, pEnv))
	sDir := filepath.Join(cacheHome(), "pawbar", "shaders", fmt.Sprintf("%x", key))
	return shaderPlan{
		list:         list,
		omitted:      omitted,
		omittedNames: omittedNames,
		dprobs:       dprobs,
		pOn:          pOn,
		pSet:         pSet,
		cDir:         cDir,
		sDir:         sDir,
		kStamp:       kStamp,
		sStamp:       sStamp,
	}, pErr
}

func buildShaders(plan shaderPlan, k config.KittySettings, doPrewarmKitty bool) shaderBuildResult {
	persist, err := shaderProblem(k)
	if err != nil {
		return shaderBuildResult{err: err}
	}
	if plan.pSet {
		persist = plan.pOn
	}
	res, err := installEffects(effects.Options{
		Dir: plan.sDir, Cache: plan.cDir, Kitty: k.Command, Persist: persist, Omitted: plan.omittedNames,
	}, plan.list)
	if err != nil {
		return shaderBuildResult{err: err}
	}
	allProbs := append(slices.Clone(plan.dprobs), res.Problems...)
	var names, warns []string
	for _, p := range allProbs {
		warns = append(warns, fmt.Sprintf("shaders: %v", p))
		names = append(names, p.Effect)
	}
	if len(plan.dprobs) == 0 && plan.kStamp != "" && plan.sStamp != "" {
		saveShaderStamp(plan.sDir, shaderStamp{
			Persist:  persist,
			Override: res.Override,
			Warnings: warns,
			BadNames: names,
		})
	}
	var preErr error
	if doPrewarmKitty {
		preErr = prewarmKitty(k.Command, filepath.Join(plan.sDir, "katnip.pipeline"))
	}
	return shaderBuildResult{
		override:    res.Override,
		pipelineDir: plan.sDir,
		persist:     persist,
		warnings:    warns,
		badNames:    names,
		prewarmErr:  preErr,
	}
}

func (s *supervisor) applyCachedShaders(plan shaderPlan) ([]string, bool) {
	if len(plan.dprobs) != 0 || plan.kStamp == "" || plan.sStamp == "" {
		return nil, false
	}
	st, ok := loadShaderStamp(plan.sDir)
	if !ok {
		return nil, false
	}
	ov, ready := effects.PipelineReady(plan.sDir)
	if !ready || ov != st.Override {
		return nil, false
	}
	for _, w := range st.Warnings {
		s.log.Warn().Msg(w)
	}
	if len(st.BadNames) > 0 {
		notify("pawbar: effects left out", strings.Join(st.BadNames, ", ")+": see the log")
	}
	s.log.Info().Msgf("shaders: on, persist %s", onOff(st.Persist))
	s.persist = st.Persist
	s.pipelineDir = plan.sDir
	return []string{st.Override}, true
}

func (s *supervisor) applyBuildResult(res shaderBuildResult) []string {
	if res.err != nil {
		s.log.Warn().Msgf("shaders: %v. shader effects are off", res.err)
		notify("pawbar: shader effects are off", res.err.Error())
		return nil
	}
	for _, w := range res.warnings {
		s.log.Warn().Msg(w)
	}
	if len(res.badNames) > 0 {
		notify("pawbar: effects left out", strings.Join(res.badNames, ", ")+": see the log")
	}
	if res.prewarmErr != nil {
		s.log.Debug().Msgf("shaders: kitty cache prewarm: %v", res.prewarmErr)
	}
	s.log.Info().Msgf("shaders: on, persist %s", onOff(res.persist))
	s.persist = res.persist
	s.pipelineDir = res.pipelineDir
	return []string{res.override}
}

func (s *supervisor) spawnUnusedPrewarm(plan shaderPlan, persist bool) {
	if !s.shaderSettings.PrewarmUnused || len(plan.omitted) == 0 {
		return
	}
	kittyCmd := s.kitty.Command
	go func() {
		if err := warmEffectCache(effects.Options{
			Cache: plan.cDir, Kitty: kittyCmd, Persist: persist,
		}, plan.omitted); err != nil {
			s.log.Debug().Msgf("shaders: prewarm unused: %v", err)
		}
	}()
}

// initShaders resolves shader overrides for supervisor.run: uses the cached
// pipeline when warm, compiles in background when async + shared kitty is on,
// or compiles synchronously otherwise.
func (s *supervisor) initShaders(done <-chan struct{}) []string {
	if !s.shaderSettings.Enabled {
		return nil
	}
	plan, pErr := planShadersFor(s.cfgFile, s.effectsDir, s.kitty.Command, s.shaderSettings.CompileAll)
	if pErr != nil {
		s.log.Warn().Msgf("shaders: %v, going by kitty's version", pErr)
	}
	s.omittedEffects = plan.omittedNames

	if ov, ok := s.applyCachedShaders(plan); ok {
		s.spawnUnusedPrewarm(plan, s.persist)
		return ov
	}

	if s.shaderSettings.Async && s.kitty.Shared() {
		s.log.Info().Msg("shaders: compiling in background")
		ch := make(chan shaderBuildResult, 1)
		s.shadersReadyCh = ch
		k := s.kitty
		doPrewarm := s.shaderSettings.PrewarmKittyEnabled()
		prewarmUnused := s.shaderSettings.PrewarmUnused
		go func() {
			res := buildShaders(plan, k, doPrewarm)
			select {
			case ch <- res:
			case <-done:
				return
			}
			if res.err == nil && prewarmUnused && len(plan.omitted) > 0 {
				if err := warmEffectCache(effects.Options{
					Cache: plan.cDir, Kitty: k.Command, Persist: res.persist,
				}, plan.omitted); err != nil {
					s.log.Debug().Msgf("shaders: prewarm unused: %v", err)
				}
			}
		}()
		return nil
	}

	ov := s.applyBuildResult(buildShaders(plan, s.kitty, false))
	if ov != nil {
		s.spawnUnusedPrewarm(plan, s.persist)
	}
	return ov
}

// shaderOverrides decides synchronously whether this run uses shader effects.
func (s *supervisor) shaderOverrides() []string {
	if !s.shaderSettings.Enabled {
		return nil
	}
	plan, pErr := planShadersFor(s.cfgFile, s.effectsDir, s.kitty.Command, s.shaderSettings.CompileAll)
	if pErr != nil {
		s.log.Warn().Msgf("shaders: %v, going by kitty's version", pErr)
	}
	s.omittedEffects = plan.omittedNames
	if ov, ok := s.applyCachedShaders(plan); ok {
		return ov
	}
	return s.applyBuildResult(buildShaders(plan, s.kitty, false))
}

// runShadersCmd implements `pawbar shaders <subcommand>`.
func runShadersCmd(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: pawbar shaders warmup [--all] [--no-kitty] [--config path]")
		return 2
	}
	switch args[0] {
	case "warmup":
		return runShadersWarmup(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown shaders command %q (valid: warmup)\n", args[0])
		return 2
	}
}

func runShadersWarmup(args []string) int {
	fs := flag.NewFlagSet("shaders warmup", flag.ContinueOnError)
	cfgFlag := fs.String("config", "", "config file `path`")
	allFlag := fs.Bool("all", false, "also precompile unused built-in and user effects into cache")
	noKitty := fs.Bool("no-kitty", false, "skip warming kitty's glsl shader cache")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *cfgFlag != "" {
		os.Setenv("PAWBAR_CONFIG", *cfgFlag)
	}

	t0 := time.Now()
	cfgPath := configPath()
	f, issues := config.Read(cfgPath)
	if issues.Fatal() {
		for _, is := range issues {
			fmt.Fprintf(os.Stderr, "%s:%s\n", cfgPath, is.Error())
		}
		return 1
	}

	effectsDir := f.Bar.ResolveEffectsDir(cfgPath)
	plan, pErr := planShadersFor(f, effectsDir, f.Bar.Kitty.Command, f.Bar.Shaders.CompileAll)
	if pErr != nil {
		fmt.Fprintf(os.Stderr, "shaders: %v, going by kitty's version\n", pErr)
	}

	tBuild := time.Now()
	res := buildShaders(plan, f.Bar.Kitty, false)
	if res.err != nil {
		fmt.Fprintf(os.Stderr, "shaders warmup: %v\n", res.err)
		return 1
	}
	buildDur := time.Since(tBuild)
	for _, w := range res.warnings {
		fmt.Fprintln(os.Stderr, w)
	}

	var kittyDur time.Duration
	wantKitty := !*noKitty && f.Bar.Shaders.PrewarmKittyEnabled()
	if wantKitty {
		tKitty := time.Now()
		if err := prewarmKitty(f.Bar.Kitty.Command, filepath.Join(res.pipelineDir, "katnip.pipeline")); err != nil {
			fmt.Fprintf(os.Stderr, "shaders warmup: kitty cache prewarm failed: %v\n", err)
			return 1
		}
		kittyDur = time.Since(tKitty)
	}

	var extraDur time.Duration
	extraCount := 0
	if *allFlag && len(plan.omitted) > 0 {
		tExtra := time.Now()
		if err := warmEffectCache(effects.Options{
			Cache: plan.cDir, Kitty: f.Bar.Kitty.Command, Persist: res.persist,
		}, plan.omitted); err != nil {
			fmt.Fprintf(os.Stderr, "shaders warmup: warming unused effects: %v\n", err)
			return 1
		}
		extraCount = len(plan.omitted)
		extraDur = time.Since(tExtra)
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("%d effect(s) in %s", len(plan.list), buildDur.Round(time.Millisecond)))
	if wantKitty {
		parts = append(parts, fmt.Sprintf("kitty cache in %s", kittyDur.Round(time.Millisecond)))
	}
	if extraCount > 0 {
		parts = append(parts, fmt.Sprintf("%d extra effect(s) in %s", extraCount, extraDur.Round(time.Millisecond)))
	}
	fmt.Printf("shaders warmup: %s (total %s)\n", strings.Join(parts, ", "), time.Since(t0).Round(time.Millisecond))
	return 0
}

func (s *supervisor) reportPendingEffects() {
	if !s.shaderSettings.Enabled || s.pipelineDir == "" || len(s.omittedEffects) == 0 {
		return
	}
	required := s.cfgFile.RequiredEffects()
	var pending []string
	for _, name := range s.omittedEffects {
		if required[name] {
			pending = append(pending, name)
		}
	}
	if len(pending) > 0 && !slices.Equal(pending, s.pendingEffects) {
		s.log.Warn().Msgf("shaders: restart pawbar to load effects: %s", strings.Join(pending, ", "))
	}
	s.pendingEffects = pending
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func cacheHome() string {
	if dir := os.Getenv("XDG_CACHE_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(os.Getenv("HOME"), ".cache")
}

// effectsCache holds slangc's check results, kept apart so a reinstall of
// the pipeline does not throw them away
func effectsCache() string { return filepath.Join(cacheHome(), "pawbar", "effects") }

// watchEffects notifies when a .slang file in dir changes. kitty loads
// custom_shaders only at startup, so pawbar can only tell the user to restart.
func watchEffects(done <-chan struct{}, dir string, log zerolog.Logger) <-chan struct{} {
	if dir == "" {
		return nil
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil
	}
	if err := w.Add(dir); err != nil {
		w.Close()
		return nil
	}
	out := make(chan struct{}, 1)
	go func() {
		defer w.Close()
		var timer *time.Timer
		var timerC <-chan time.Time
		for {
			select {
			case <-done:
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if !strings.HasSuffix(ev.Name, ".slang") {
					continue
				}
				if timer == nil {
					timer = time.NewTimer(250 * time.Millisecond)
					timerC = timer.C
				} else {
					timer.Reset(250 * time.Millisecond)
				}
			case err, ok := <-w.Errors:
				if !ok {
					return
				}
				log.Warn().Msgf("shaders watch: %v", err)
			case <-timerC:
				timer, timerC = nil, nil
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out
}
