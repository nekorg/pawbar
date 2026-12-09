package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	probeKitty     = shader.Probe
	installEffects = effects.Install
	notify         = func(summary, body string) {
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

// shaderOverrides decides whether this run uses shader effects. It returns
// the kitty option that loads them, nil when they are off, and says why
// they are off once, in the log and as a notification, when the config
// asked for them. Effects that fail their check are left out and reported
// the same way, the rest still load.
func (s *supervisor) shaderOverrides() []string {
	if !s.shadersAsked {
		return nil
	}
	persist, err := shaderProblem(s.kitty)
	if err == nil {
		if on, ok, perr := persistOverride(); perr != nil {
			s.log.Warn().Msgf("shaders: %v, going by kitty's version", perr)
		} else if ok {
			persist = on
		}
		user, dprobs := effects.Discover(s.effectsDir)
		list := effects.Merge(effects.Builtins(), user)
		var res effects.Result
		res, err = installEffects(effects.Options{Dir: shaderDir(), Cache: effectsCache(), Kitty: s.kitty.Command, Persist: persist}, list)
		if err == nil {
			allProbs := append(dprobs, res.Problems...)
			var names []string
			for _, p := range allProbs {
				s.log.Warn().Msgf("shaders: %v", p)
				names = append(names, p.Effect)
			}
			if len(names) > 0 {
				notify("pawbar: effects left out", strings.Join(names, ", ")+": see the log")
			}
			s.log.Info().Msgf("shaders: on, persist %s", onOff(persist))
			s.persist = persist
			return []string{res.Override}
		}
	}
	s.log.Warn().Msgf("shaders: %v. shader effects are off", err)
	notify("pawbar: shader effects are off", err.Error())
	return nil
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

// shaderDir holds the pipeline kitty loads
func shaderDir() string { return filepath.Join(cacheHome(), "pawbar", "shaders") }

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
