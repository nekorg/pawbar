package cmd

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	probeKitty     = shader.Probe
	installEffects = effects.Install
	binStamp       = shader.BinStamp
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

// shaderOverrides decides whether this run uses shader effects. It returns
// the kitty option that loads them, nil when they are off, and says why
// they are off once, in the log and as a notification, when the config
// asked for them. Effects that fail their check are left out and reported
// the same way, the rest still load.
func (s *supervisor) shaderOverrides() []string {
	if !s.shaderSettings.Enabled {
		return nil
	}
	user, dprobs := effects.Discover(s.effectsDir)
	list := effects.Merge(effects.Builtins(), user)
	s.omittedEffects = nil
	if !s.shaderSettings.CompileAll {
		required := s.cfgFile.RequiredEffects()
		list = slices.DeleteFunc(list, func(effect effects.Effect) bool {
			if required[effect.Name] {
				return false
			}
			s.omittedEffects = append(s.omittedEffects, effect.Name)
			return true
		})
		slices.Sort(s.omittedEffects)
	}
	pOn, pSet, pErr := persistOverride()
	if pErr != nil {
		s.log.Warn().Msgf("shaders: %v, going by kitty's version", pErr)
	}

	cDir := effectsCache()
	kStamp, sStamp := shaderBinStamps(s.kitty.Command)
	inputs := effects.InputHash(list, s.omittedEffects)
	pEnv := ""
	if pSet {
		if pOn {
			pEnv = "1"
		} else {
			pEnv = "0"
		}
	}
	key := sha256.Sum256(fmt.Appendf(nil, "%q %q %q %q %q", inputs, s.kitty.Command, kStamp, sStamp, pEnv))
	sDir := filepath.Join(cacheHome(), "pawbar", "shaders", fmt.Sprintf("%x", key))

	// a cached pipeline can be reused by any session with these inputs
	if len(dprobs) == 0 && kStamp != "" && sStamp != "" {
		if st, ok := loadShaderStamp(sDir); ok {
			if ov, ready := effects.PipelineReady(sDir); ready && ov == st.Override {
				for _, w := range st.Warnings {
					s.log.Warn().Msg(w)
				}
				if len(st.BadNames) > 0 {
					notify("pawbar: effects left out", strings.Join(st.BadNames, ", ")+": see the log")
				}
				s.log.Info().Msgf("shaders: on, persist %s", onOff(st.Persist))
				s.persist = st.Persist
				s.pipelineDir = sDir
				return []string{st.Override}
			}
		}
	}

	persist, err := shaderProblem(s.kitty)
	if err == nil {
		if pSet {
			persist = pOn
		}
		var res effects.Result
		res, err = installEffects(effects.Options{
			Dir: sDir, Cache: cDir, Kitty: s.kitty.Command, Persist: persist, Omitted: s.omittedEffects,
		}, list)
		if err == nil {
			allProbs := append(dprobs, res.Problems...)
			var names, warns []string
			for _, p := range allProbs {
				msg := fmt.Sprintf("shaders: %v", p)
				s.log.Warn().Msg(msg)
				warns = append(warns, msg)
				names = append(names, p.Effect)
			}
			if len(names) > 0 {
				notify("pawbar: effects left out", strings.Join(names, ", ")+": see the log")
			}
			if len(dprobs) == 0 && kStamp != "" && sStamp != "" {
				saveShaderStamp(sDir, shaderStamp{
					Persist:  persist,
					Override: res.Override,
					Warnings: warns,
					BadNames: names,
				})
			}
			s.log.Info().Msgf("shaders: on, persist %s", onOff(persist))
			s.persist = persist
			s.pipelineDir = sDir
			return []string{res.Override}
		}
	}
	s.log.Warn().Msgf("shaders: %v. shader effects are off", err)
	notify("pawbar: shader effects are off", err.Error())
	return nil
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
