package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nekorg/katnip/shader"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/rs/zerolog"
)

func shaderSupervisor(t *testing.T, on bool, avail error) (*supervisor, *[]string) {
	t.Helper()
	var notes []string
	oldA, oldI, oldN := probeKitty, installEffects, notify
	t.Cleanup(func() { probeKitty, installEffects, notify = oldA, oldI, oldN })
	probeKitty = func(string) (shader.Kitty, error) { return shader.Kitty{Version: [3]int{0, 51, 1}}, avail }
	installEffects = func(o effects.Options, _ []effects.Effect) (effects.Result, error) {
		return effects.Result{Override: "custom_shaders=" + o.Dir + "/katnip.pipeline"}, nil
	}
	notify = func(summary, body string) { notes = append(notes, summary+": "+body) }
	t.Setenv("XDG_CACHE_HOME", "/cache")
	k := config.KittySettings{}
	return newSupervisor(zerolog.New(io.Discard), config.OutputSel{}, nil, &config.File{
		Bar: config.BarSettings{Kitty: k, Shaders: config.Shaders{Toggle: config.Toggle[config.ShaderSettings]{On: on, Val: config.ShaderSettings{PrewarmKitty: true}}}},
	}, nil), &notes
}

func TestShadersOffByConfigLoadNothingAndSayNothing(t *testing.T) {
	s, notes := shaderSupervisor(t, false, nil)
	if ov := s.shaderOverrides(); ov != nil || len(*notes) != 0 {
		t.Fatalf("ov=%v notes=%v", ov, *notes)
	}
}

func TestShadersOnAndAvailableInstallIntoTheCache(t *testing.T) {
	s, notes := shaderSupervisor(t, true, nil)
	ov := s.shaderOverrides()
	want := "custom_shaders=" + filepath.Join(s.pipelineDir, "katnip.pipeline")
	if len(ov) != 1 || ov[0] != want || filepath.Dir(s.pipelineDir) != "/cache/pawbar/shaders" || len(*notes) != 0 {
		t.Fatalf("ov=%v notes=%v", ov, *notes)
	}
}

func TestShadersUnavailableNotifyOnceWithTheReason(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: slangc", shader.ErrNoSlangc), "install shader-slang (or set SLANGC)"},
		{fmt.Errorf("%w: 0.48.0, need 0.49.0", shader.ErrOldKitty), "0.48.0, need 0.49.0"},
		{errors.New("exec: kitty: not found"), "cannot check kitty"},
	} {
		s, notes := shaderSupervisor(t, true, c.err)
		if ov := s.shaderOverrides(); ov != nil {
			t.Errorf("%v: loaded %v anyway", c.err, ov)
		}
		if len(*notes) != 1 || !strings.Contains((*notes)[0], c.want) || !strings.Contains((*notes)[0], "shader effects are off") {
			t.Errorf("%v: notes = %v", c.err, *notes)
		}
	}
}

func TestShaderOptionGoesAfterTheUsersOverrides(t *testing.T) {
	k := config.KittySettings{Overrides: []string{"custom_shaders=/mine.pipeline"}}
	o := instanceOverrides(k, [3]int{0, 51, 1}, "", []string{"custom_shaders=/ours"})
	if o[len(o)-1] != "custom_shaders=/ours" {
		t.Fatalf("last override = %q", o[len(o)-1])
	}
}

func TestInputDelayOnlyBeforeKitty1(t *testing.T) {
	for _, c := range []struct {
		ver  [3]int
		want bool
	}{
		{[3]int{0, 51, 1}, true},
		{[3]int{0, 42, 2}, true},
		{[3]int{}, true}, // unknown keeps it
		{[3]int{1, 0, 0}, false},
		{[3]int{1, 2, 0}, false},
	} {
		got := slices.Contains(instanceOverrides(config.KittySettings{}, c.ver, "", nil), "input_delay=0")
		if got != c.want {
			t.Errorf("kitty %v: input_delay=0 sent = %v, want %v", c.ver, got, c.want)
		}
	}
}

func TestBrokenEffectsAreReportedAndTheRestLoad(t *testing.T) {
	s, notes := shaderSupervisor(t, true, nil)
	installEffects = func(o effects.Options, _ []effects.Effect) (effects.Result, error) {
		return effects.Result{
			Override: "custom_shaders=" + o.Dir + "/katnip.pipeline",
			Problems: []effects.Problem{{Effect: "ember", File: "ember.slang", Err: errors.New("ember.slang:3:1: oops")}},
		}, nil
	}
	if ov := s.shaderOverrides(); len(ov) != 1 {
		t.Fatalf("ov = %v, want the pipeline anyway", ov)
	}
	if len(*notes) != 1 || !strings.Contains((*notes)[0], "ember") || strings.Contains((*notes)[0], "shader effects are off") {
		t.Fatalf("notes = %v", *notes)
	}
}

func TestPersistFollowsKittyUnlessTheEnvSaysOtherwise(t *testing.T) {
	for _, c := range []struct {
		version [3]int
		mode    persistMode
		want    bool
	}{
		{[3]int{0, 51, 1}, persistAuto, false},
		{[3]int{0, 51, 2}, persistAuto, true},
		{[3]int{0, 51, 1}, persistOn, true},
		{[3]int{0, 52, 0}, persistOff, false},
	} {
		s, _ := shaderSupervisor(t, true, nil)
		probeKitty = func(string) (shader.Kitty, error) { return shader.Kitty{Version: c.version}, nil }
		kittyPersist = c.mode
		t.Cleanup(func() { kittyPersist = persistAuto })
		var got bool
		installEffects = func(o effects.Options, _ []effects.Effect) (effects.Result, error) {
			got = o.Persist
			return effects.Result{Override: "custom_shaders=x"}, nil
		}
		s.shaderOverrides()
		if got != c.want {
			t.Errorf("kitty %v --kitty-persist=%q: persist %v, want %v", c.version, c.mode, got, c.want)
		}
	}
}

func TestKittyPersistValues(t *testing.T) {
	for in, want := range map[string]persistMode{"": persistAuto, "auto": persistAuto, "on": persistOn, "1": persistOn, "off": persistOff, "0": persistOff} {
		var m persistMode
		if err := m.UnmarshalText([]byte(in)); err != nil || m != want {
			t.Errorf("%q: got %q, %v", in, m, err)
		}
	}
	var m persistMode
	if err := m.UnmarshalText([]byte("yes")); err == nil {
		t.Error("yes should be rejected")
	}
}

func TestUserShadersOverrideBuiltinsAndLoadFromEffectsDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "glow.slang"), []byte("user-glow"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ember.slang"), []byte("user-ember"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, notes := shaderSupervisor(t, true, nil)
	s.effectsDir = dir
	s.shaderSettings.Val.CompileAll = true
	var got []effects.Effect
	installEffects = func(o effects.Options, list []effects.Effect) (effects.Result, error) {
		got = list
		return effects.Result{Override: "custom_shaders=x"}, nil
	}
	if ov := s.shaderOverrides(); len(ov) != 1 || len(*notes) != 0 {
		t.Fatalf("ov=%v notes=%v", ov, *notes)
	}
	byName := map[string]string{}
	for _, e := range got {
		byName[e.Name] = string(e.Source)
	}
	if byName["glow"] != "user-glow" || byName["ember"] != "user-ember" {
		t.Fatalf("merged effects = %v", byName)
	}
	if len(byName) != len(effects.Builtins())+1 || len(s.omittedEffects) != 0 {
		t.Fatalf("compiled %d effects, omitted %v", len(byName), s.omittedEffects)
	}
}

func TestScopedShadersCompileRequiredEffectsAndReportChanges(t *testing.T) {
	s, _ := shaderSupervisor(t, true, nil)
	s.effectsDir = t.TempDir()
	for _, name := range []string{"ember", "spare"} {
		if err := os.WriteFile(filepath.Join(s.effectsDir, name+".slang"), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setConfig := func(name string) {
		t.Helper()
		f, issues := config.Load([]byte("bar:\n  shaders: true\n  effects: "+name+"\n"), "")
		if len(issues) > 0 {
			t.Fatal(issues)
		}
		s.cfgFile = f
	}
	setConfig("ember")
	installEffects = func(o effects.Options, list []effects.Effect) (effects.Result, error) {
		if len(list) != 1 || list[0].Name != "ember" {
			t.Fatalf("installed effects = %v, want ember only", list)
		}
		if !slices.Contains(o.Omitted, "spare") || !slices.Contains(o.Omitted, "glow") {
			t.Fatalf("omitted effects = %v", o.Omitted)
		}
		return effects.Result{Override: "custom_shaders=x"}, nil
	}
	if ov := s.shaderOverrides(); len(ov) != 1 {
		t.Fatalf("overrides = %v", ov)
	}
	var log bytes.Buffer
	s.log = zerolog.New(&log)
	setConfig("spare")
	s.reportPendingEffects()
	s.reportPendingEffects()
	if msg := log.String(); strings.Count(msg, "restart pawbar to load effects: spare") != 1 {
		t.Fatalf("log = %s", msg)
	}
}

func TestShaderStartupFastPathSkipsProbeAndInstall(t *testing.T) {
	cache := t.TempDir()
	userDir := t.TempDir()
	s, _ := shaderSupervisor(t, true, nil)
	t.Setenv("XDG_CACHE_HOME", cache)
	s.effectsDir = userDir

	oldB := binStamp
	t.Cleanup(func() { binStamp = oldB })
	binStamp = func(cmd string) (string, error) { return cmd + "\x001\x001", nil }

	probes, installs := 0, 0
	probeKitty = func(string) (shader.Kitty, error) {
		probes++
		return shader.Kitty{Version: [3]int{0, 52, 0}}, nil
	}
	installEffects = func(o effects.Options, _ []effects.Effect) (effects.Result, error) {
		installs++
		if err := os.MkdirAll(o.Dir, 0o755); err != nil {
			return effects.Result{}, err
		}
		pl := filepath.Join(o.Dir, "katnip.pipeline")
		if err := os.WriteFile(pl, []byte("startgroup\nendgroup\n"), 0o644); err != nil {
			return effects.Result{}, err
		}
		if err := os.WriteFile(filepath.Join(o.Dir, "effects.json"), []byte(`{"version":5,"persist":true,"effects":[]}`), 0o644); err != nil {
			return effects.Result{}, err
		}
		return effects.Result{Override: "custom_shaders=" + pl}, nil
	}

	ov1 := s.shaderOverrides()
	if len(ov1) != 1 || probes != 1 || installs != 1 || !s.persist {
		t.Fatalf("first run: ov=%v probes=%d installs=%d persist=%v", ov1, probes, installs, s.persist)
	}

	// second run with unchanged inputs skips Probe and Install
	s.persist = false
	ov2 := s.shaderOverrides()
	if len(ov2) != 1 || ov2[0] != ov1[0] || probes != 1 || installs != 1 || !s.persist {
		t.Fatalf("second run: ov=%v probes=%d installs=%d persist=%v", ov2, probes, installs, s.persist)
	}

	// adding a user .slang invalidates the fast path
	if err := os.WriteFile(filepath.Join(userDir, "ember.slang"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.shaderOverrides()
	if probes != 2 || installs != 2 {
		t.Fatalf("after user shader added: probes=%d installs=%d, want 2, 2", probes, installs)
	}

	// changing --kitty-persist invalidates the fast path
	t.Cleanup(func() { kittyPersist = persistAuto })
	kittyPersist = persistOff
	previousDir := s.pipelineDir
	s.shaderOverrides()
	if probes != 3 || installs != 3 || s.persist || s.pipelineDir == previousDir {
		t.Fatalf("after persist env change: probes=%d installs=%d persist=%v dir=%s", probes, installs, s.persist, s.pipelineDir)
	}
	kittyPersist = persistAuto
	s.shaderOverrides()
	if probes != 3 || installs != 3 || !s.persist || s.pipelineDir != previousDir {
		t.Fatalf("restored cache: probes=%d installs=%d persist=%v dir=%s", probes, installs, s.persist, s.pipelineDir)
	}
}

func TestAsyncShadersCompileInBackgroundWithPrewarm(t *testing.T) {
	cache := t.TempDir()
	s, notes := shaderSupervisor(t, true, nil)
	t.Setenv("XDG_CACHE_HOME", cache)
	s.effectsDir = t.TempDir()
	s.shaderSettings.Val.Async = true
	s.shaderSettings.Val.PrewarmUnused = true

	oldP, oldW := prewarmKitty, warmEffectCache
	t.Cleanup(func() { prewarmKitty, warmEffectCache = oldP, oldW })

	prewarmed := make(chan string, 1)
	prewarmKitty = func(_, pl string) error {
		prewarmed <- pl
		return nil
	}
	unusedWarmed := make(chan int, 1)
	warmEffectCache = func(_ effects.Options, list []effects.Effect) error {
		unusedWarmed <- len(list)
		return nil
	}

	done := make(chan struct{})
	defer close(done)
	if ov := s.initShaders(done); ov != nil {
		t.Fatalf("async initShaders returned %v immediately, want nil", ov)
	}
	if s.shadersReadyCh == nil {
		t.Fatal("async initShaders did not start background build")
	}

	select {
	case res := <-s.shadersReadyCh:
		if res.err != nil || res.override == "" {
			t.Fatalf("async result = %+v", res)
		}
		ov := s.applyBuildResult(res)
		if len(ov) != 1 || len(*notes) != 0 {
			t.Fatalf("applyBuildResult ov=%v notes=%v", ov, *notes)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for async shader result")
	}

	select {
	case pl := <-prewarmed:
		if !strings.HasSuffix(pl, "katnip.pipeline") {
			t.Fatalf("prewarmed path = %q", pl)
		}
	case <-time.After(time.Second):
		t.Fatal("expected kitty cache prewarm in async mode")
	}

	select {
	case n := <-unusedWarmed:
		if n == 0 {
			t.Fatal("expected unused effects to be warmed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for prewarm_unused")
	}
}

func TestShadersWarmupCommand(t *testing.T) {
	cache := t.TempDir()
	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "pawbar.yaml")
	if err := os.WriteFile(cfgPath, []byte("bar:\n  shaders: true\n  effects: glow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("PAWBAR_CONFIG", cfgPath)
	t.Setenv("PAWBAR_KITTY_CMD", "/custom/kitty-master")
	t.Cleanup(func() { config.SetKittyCommand(""); cfgFlag = "" })

	oldA, oldI, oldP, oldW := probeKitty, installEffects, prewarmKitty, warmEffectCache
	t.Cleanup(func() { probeKitty, installEffects, prewarmKitty, warmEffectCache = oldA, oldI, oldP, oldW })

	var gotProbe, gotInstall, gotPrewarm string
	probeKitty = func(cmd string) (shader.Kitty, error) {
		gotProbe = cmd
		return shader.Kitty{Version: [3]int{0, 52, 0}}, nil
	}
	installCalls, prewarmCalls, unusedCalls := 0, 0, 0
	installEffects = func(o effects.Options, list []effects.Effect) (effects.Result, error) {
		installCalls++
		gotInstall = o.Kitty
		return effects.Result{Override: "custom_shaders=" + filepath.Join(o.Dir, "katnip.pipeline")}, nil
	}
	prewarmKitty = func(cmd, _ string) error {
		prewarmCalls++
		gotPrewarm = cmd
		return nil
	}
	warmEffectCache = func(_ effects.Options, list []effects.Effect) error {
		unusedCalls += len(list)
		return nil
	}

	if code := run([]string{"shaders", "warmup", "--no-kitty"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("warmup --no-kitty exited %d", code)
	}
	if installCalls != 1 || prewarmCalls != 0 || unusedCalls != 0 {
		t.Fatalf("no-kitty: install=%d prewarm=%d unused=%d", installCalls, prewarmCalls, unusedCalls)
	}

	if code := run([]string{"shaders", "warmup", "--all"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("warmup --all exited %d", code)
	}
	if installCalls != 2 || prewarmCalls != 1 || unusedCalls == 0 {
		t.Fatalf("all: install=%d prewarm=%d unused=%d", installCalls, prewarmCalls, unusedCalls)
	}
	if gotProbe != "/custom/kitty-master" || gotInstall != "/custom/kitty-master" || gotPrewarm != "/custom/kitty-master" {
		t.Fatalf("kitty cmd propagation: probe=%q install=%q prewarm=%q", gotProbe, gotInstall, gotPrewarm)
	}
}
