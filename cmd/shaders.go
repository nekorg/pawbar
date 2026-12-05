package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/nekorg/katnip/shader"
	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/glow"
)

// seams for tests
var (
	shadersAvailable = shader.Available
	installGlow      = glow.Install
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
// asked for them.
func (s *supervisor) shaderOverrides() []string {
	if !s.kitty.Shaders.Enabled {
		return nil
	}
	err := shaderProblem(s.kitty)
	if err == nil {
		var ov string
		ov, err = installGlow(shaderDir())
		if err == nil {
			s.log.Info().Msg("shaders: on")
			return []string{ov}
		}
	}
	s.log.Warn().Msgf("shaders: %v. shader effects are off", err)
	notify("pawbar: shader effects are off", err.Error())
	return nil
}

func shaderDir() string {
	dir := os.Getenv("XDG_CACHE_HOME")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), ".cache")
	}
	return filepath.Join(dir, "pawbar", "shaders")
}
