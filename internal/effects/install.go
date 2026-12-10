// Package effects is pawbar's shader effects: effect files declaring their
// parameters in plain slang, checked one by one with slangc and combined
// into one kitty pipeline, and the strip that tells the pipeline which
// module runs which effect with what values.
package effects

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing/fstest"

	"github.com/nekorg/katnip/shader"
)

const (
	// Event turns the pipeline on for one panel, see katnip.Kitty.ShaderEvent.
	Event = "pawbar-fx"
	// Env is set on a panel's environment to the pipeline's directory when
	// its kitty loaded the pipeline.
	Env = "PAWBAR_SHADERS"

	// bump when moduleSource changes what it generates, it voids cached checks
	genVersion = 8

	manifestFile = "effects.json"
	manifestVer  = 5
	// ids are a byte in the strip, 0 is no effect
	maxEffects = 255
)

//go:embed pawbar_v1.slang
var librarySource []byte

//go:embed builtin/*.slang
var builtinFiles embed.FS

// Builtins are the effects pawbar ships.
func Builtins() []Effect {
	names, _ := fs.Glob(builtinFiles, "builtin/*.slang")
	out := make([]Effect, 0, len(names))
	for _, n := range names {
		src, _ := builtinFiles.ReadFile(n)
		out = append(out, Effect{Name: strings.TrimSuffix(path.Base(n), ".slang"), File: n, Source: src})
	}
	return out
}

// InputHash fingerprints everything Install depends on besides the external
// kitty and slangc binaries.
func InputHash(list []Effect, omitted []string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d\x00%d\x00%s\x00", genVersion, manifestVer, shader.LibKey())
	fmt.Fprintf(h, "%d\x00", len(librarySource))
	h.Write(librarySource)
	for _, e := range list {
		fmt.Fprintf(h, "%s\x00%s\x00%d\x00", e.Name, e.File, len(e.Source))
		h.Write(e.Source)
	}
	for _, name := range omitted {
		fmt.Fprintf(h, "\x00omitted:%s", name)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// PipelineReady reports whether dir already holds a valid installed pipeline
// and manifest, returning the kitty custom_shaders override when it does.
func PipelineReady(dir string) (string, bool) {
	pl := filepath.Join(dir, "katnip.pipeline")
	if _, err := os.Stat(pl); err != nil {
		return "", false
	}
	if _, err := Load(dir); err != nil {
		return "", false
	}
	abs, err := filepath.Abs(pl)
	if err != nil {
		return "", false
	}
	return "custom_shaders=" + abs, true
}

// Options say where things go.
type Options struct {
	// Dir receives the pipeline
	Dir string
	// Cache keeps check results between runs
	Cache string
	// Kitty is the kitty command, "" for kitty
	Kitty string
	// known effects excluded before compilation
	Omitted []string
	// Persist is whether the pipeline may use kitty's persist texture: kitty
	// has to size it to each OS window, see shader.PersistKitty
	Persist bool
}

// Problem is an effect left out of the pipeline.
type Problem struct {
	Effect string
	File   string
	Err    error
}

func (p Problem) Error() string { return fmt.Sprintf("effect %s (%s): %v", p.Effect, p.File, p.Err) }

// Result is what Install loaded.
type Result struct {
	// Override is the kitty option that loads the pipeline
	Override string
	Set      *Set
	Problems []Problem
}

type loaded struct {
	Effect
	Decl Decl
}

// Install checks every effect on its own, leaves out the ones that fail and
// writes the rest into one pipeline in o.Dir. An error means no pipeline at
// all; a failing effect is a Problem and the others still load.
func Install(o Options, list []Effect) (Result, error) {
	var res Result
	seen := map[string]bool{}
	var ok []Effect
	for _, e := range list {
		switch {
		case !ValidName(e.Name):
			res.Problems = append(res.Problems, Problem{e.Name, e.File, errors.New("not a valid effect name")})
		case seen[e.Name]:
			res.Problems = append(res.Problems, Problem{e.Name, e.File, errors.New("another effect has this name")})
		case len(ok) == maxEffects:
			res.Problems = append(res.Problems, Problem{e.Name, e.File, fmt.Errorf("more than %d effects", maxEffects)})
		default:
			seen[e.Name] = true
			ok = append(ok, e)
		}
	}

	c, err := shader.NewChecker(filepath.Join(o.Cache, "lib"), o.Kitty, map[string][]byte{library: librarySource})
	if err != nil {
		return res, err
	}
	checked := make([]checkResult, len(ok))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, e := range ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			checked[i] = check(c, o.Cache, e)
		}()
	}
	wg.Wait()

	var effects []loaded
	var quiet []string
	files := fstest.MapFS{library: {Data: librarySource}}
	modules := []string{library}
	for i, e := range ok {
		r := checked[i]
		if r.err != nil {
			res.Problems = append(res.Problems, Problem{e.Name, e.File, r.err})
			continue
		}
		// update and Pixels run in the update pass, which needs persist. not a
		// problem: the effect is fine, this kitty is not
		if (r.decl.Update || r.decl.Pixels) && !o.Persist {
			quiet = append(quiet, e.Name)
			continue
		}
		effects = append(effects, loaded{e, r.decl})
		name := module(e.Name) + ".slang"
		files[name] = &fstest.MapFile{Data: []byte(moduleSource(e, r.decl))}
		modules = append(modules, name)
	}
	slots, bulk, pixels, history := false, false, false, 0
	hasBg, hasBgPost := false, false
	for _, l := range effects {
		slots = slots || len(l.Decl.State) > 0
		bulk = bulk || l.Decl.HasBulk()
		pixels = pixels || l.Decl.Pixels
		history = max(history, l.Decl.History)
		switch l.Decl.EffectiveStage() {
		case StageBg:
			hasBg = true
		case StageBgPost:
			hasBgPost = true
		}
	}
	needBg := hasBg || hasBgPost
	files[dispatcher] = &fstest.MapFile{Data: []byte(dispatcherSource(effects, needBg, hasBgPost))}
	store := o.Persist && (slots || bulk || pixels || history > 0)

	var textures []string
	if store || needBg {
		textures = append(textures, "a")
	}
	if hasBgPost {
		textures = append(textures, "b")
	}
	if store {
		textures = append(textures, "persist")
	}

	var groups []shader.Group
	addGroup := func(output string, shaders ...string) {
		g := shader.Group{Output: output, Shaders: shaders}
		if len(groups) == 0 {
			g.On = Event
		} else {
			g.Attach = true
		}
		groups = append(groups, g)
	}
	if store {
		// update writes a, copy moves a into persist before bg reuses a
		files[updater] = &fstest.MapFile{Data: []byte(updateSource(effects, history))}
		addGroup("a", updater)
		addGroup("persist", shader.StoreCopy)
	}
	if needBg {
		files[bgPass] = &fstest.MapFile{Data: []byte(bgSource(effects))}
		addGroup("a", bgPass)
	}
	if hasBgPost {
		files[bgPostPass] = &fstest.MapFile{Data: []byte(bgPostSource(effects))}
		addGroup("b", bgPostPass)
	}
	addGroup("", dispatcher)

	pl := shader.Pipeline{
		Textures: textures,
		Files:    files,
		Modules:  modules,
		Groups:   groups,
	}
	res.Override, err = shader.Install(o.Dir, pl)
	if err != nil {
		return res, err
	}
	// a valid name that did not load exists all the same: asking for it is
	// not a typo
	missing := append(quiet, o.Omitted...)
	for _, p := range res.Problems {
		if ValidName(p.Effect) && !slices.ContainsFunc(effects, func(l loaded) bool { return l.Name == p.Effect }) {
			missing = append(missing, p.Effect)
		}
	}
	res.Set = newSet(effects, missing)
	res.Set.persist, res.Set.store, res.Set.history = o.Persist, store, history
	res.Set.slots = store && slots
	res.Set.pages = store && bulk
	res.Set.hasBg, res.Set.hasBgPost = needBg, hasBgPost
	if err := res.Set.save(filepath.Join(o.Dir, manifestFile)); err != nil {
		return res, err
	}
	return res, nil
}

type checkResult struct {
	decl Decl
	err  error
}

type cached struct {
	Error string `json:"error,omitempty"`
	Decl  Decl   `json:"decl"`
}

// check reads the effect's declaration and compiles it the way kitty will,
// both with slangc, so a run costs a few hundred ms. Results are cached by
// everything they depend on, failures too: the same input fails the same.
func check(c *shader.Checker, cache string, e Effect) checkResult {
	h := sha256.New()
	h.Write(c.Key())
	// the stub carries the effect and how it gets wrapped
	fmt.Fprintf(h, "%d\x00", genVersion)
	h.Write([]byte(stubSource(e)))
	path := filepath.Join(cache, "check", hex.EncodeToString(h.Sum(nil))+".json")
	if b, err := os.ReadFile(path); err == nil {
		var r cached
		if json.Unmarshal(b, &r) == nil {
			if r.Error != "" {
				return checkResult{err: errors.New(r.Error)}
			}
			return checkResult{decl: r.Decl}
		}
	}

	r := checkFresh(c, e)
	var out cached
	if r.err != nil {
		out.Error = r.err.Error()
	} else {
		out.Decl = r.decl
	}
	if b, err := json.Marshal(out); err == nil && os.MkdirAll(filepath.Dir(path), 0o755) == nil {
		os.WriteFile(path, b, 0o644)
	}
	return r
}

func checkFresh(c *shader.Checker, e Effect) checkResult {
	m := module(e.Name)
	refl, err := c.Reflect("chk_"+m+".slang", []byte(stubSource(e)), checkEntry)
	if err != nil {
		return checkResult{err: err}
	}
	_, update, pixels, hasMask, usesRects := shape(e.Source)
	d, err := parseDecl(refl, paramsVar, stateVar, update, pixels, hasMask)
	if err != nil {
		return checkResult{err: err}
	}
	d.UsesRects = usesRects
	// the generated part can fail too, on names slang reserves for instance
	if err := c.Module(m+".slang", []byte(moduleSource(e, d))); err != nil {
		return checkResult{err: err}
	}
	l := loaded{e, d}
	if err := c.Link("lnk_"+m+".slang", []byte(linkSource(l)), checkEntry); err != nil {
		return checkResult{err: err}
	}
	switch d.EffectiveStage() {
	case StageBg:
		if err := c.Link("bg_"+m+".slang", []byte(linkBgSource(l)), checkEntry); err != nil {
			return checkResult{err: err}
		}
	case StageBgPost:
		if err := c.Link("bgp_"+m+".slang", []byte(linkBgPostSource(l)), checkEntry); err != nil {
			return checkResult{err: err}
		}
	}
	if len(d.State) > 0 || d.History > 0 || d.Pixels {
		if err := c.Link("upd_"+m+".slang", []byte(linkUpdateSource(l)), checkEntry); err != nil {
			return checkResult{err: err}
		}
	}
	return checkResult{decl: d}
}
