package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nekorg/katnip/shader"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/effects"
)

// seams for tests
var (
	shadersAvailable = shader.Available
	installEffects   = effects.Install
	notify           = func(summary, body string) {
		cmd := exec.Command("notify-send", "-a", "pawbar", summary, body)
		if cmd.Start() == nil {
			go cmd.Wait()
		}
	}
)

// shaderProblem says why shader effects cannot run, in words for the user.
// nil when they can.
func shaderProblem(k config.KittySettings) error {
	err := shadersAvailable(k.Command)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, shader.ErrNoSlangc):
		return errors.New("slangc not found, install shader-slang (or set SLANGC)")
	case errors.Is(err, shader.ErrOldKitty):
		return err
	default:
		return errors.New("cannot check kitty: " + err.Error())
	}
}

// shaderOverrides decides whether this run uses shader effects. It returns
// the kitty option that loads them, nil when they are off, and says why
// they are off once, in the log and as a notification, when the config
// asked for them. Effects that fail their check are left out and reported
// the same way, the rest still load.
func (s *supervisor) shaderOverrides() []string {
	if !s.shadersAsked {
		return nil
	}
	err := shaderProblem(s.kitty)
	if err == nil {
		var res effects.Result
		res, err = installEffects(effects.Options{Dir: shaderDir(), Cache: effectsCache(), Kitty: s.kitty.Command}, effects.Builtins())
		if err == nil {
			var names []string
			for _, p := range res.Problems {
				s.log.Warn().Msgf("shaders: %v", p)
				names = append(names, p.Effect)
			}
			if len(names) > 0 {
				notify("pawbar: effects left out", strings.Join(names, ", ")+": see the log")
			}
			s.log.Info().Msg("shaders: on")
			return []string{res.Override}
		}
	}
	s.log.Warn().Msgf("shaders: %v. shader effects are off", err)
	notify("pawbar: shader effects are off", err.Error())
	return nil
}

func cacheHome() string {
	if dir := os.Getenv("XDG_CACHE_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(os.Getenv("HOME"), ".cache")
}

// shaderDir holds the pipeline kitty loads
func shaderDir() string { return filepath.Join(cacheHome(), "pawbar", "shaders") }

// effectsCache holds slangc's check results, kept apart so a reinstall of
// the pipeline does not throw them away
func effectsCache() string { return filepath.Join(cacheHome(), "pawbar", "effects") }
