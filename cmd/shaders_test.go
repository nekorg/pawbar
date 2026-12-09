package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	k := config.KittySettings{Host: config.KittyHostNone}
	return newSupervisor(zerolog.New(io.Discard), config.OutputSel{}, nil, config.BarSettings{Kitty: k, Shaders: on}), &notes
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
	if len(ov) != 1 || ov[0] != "custom_shaders=/cache/pawbar/shaders/katnip.pipeline" || len(*notes) != 0 {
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
	o := hostConfig(k, "", []string{"custom_shaders=/ours"}).KittyOverrides
	if o[len(o)-1] != "custom_shaders=/ours" {
		t.Fatalf("last override = %q", o[len(o)-1])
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
		env     string
		want    bool
	}{
		{[3]int{0, 51, 1}, "", false},
		{[3]int{0, 51, 2}, "", true},
		{[3]int{0, 51, 1}, "1", true},
		{[3]int{0, 52, 0}, "0", false},
		{[3]int{0, 52, 0}, "yes", true},
		{[3]int{0, 51, 1}, "yes", false},
	} {
		s, _ := shaderSupervisor(t, true, nil)
		probeKitty = func(string) (shader.Kitty, error) { return shader.Kitty{Version: c.version}, nil }
		t.Setenv(PersistEnv, c.env)
		var got bool
		installEffects = func(o effects.Options, _ []effects.Effect) (effects.Result, error) {
			got = o.Persist
			return effects.Result{Override: "custom_shaders=x"}, nil
		}
		s.shaderOverrides()
		if got != c.want {
			t.Errorf("kitty %v %s=%q: persist %v, want %v", c.version, PersistEnv, c.env, got, c.want)
		}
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
}
