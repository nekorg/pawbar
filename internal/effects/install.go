// Package effects is pawbar's shader effects: effect files declaring their
// parameters in plain slang, checked with slangc and combined into one kitty
// pipeline, and the strip that tells the pipeline which module runs which
// effect with what values.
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
	"time"

	"github.com/nekorg/katnip/shader"
)

const (
	// Event turns the pipeline on for one panel, see katnip.Panel.Event.
	Event = "pawbar-fx"
	// TickOn and TickOff start and stop kitty redrawing a panel every
	// refresh, for [Animated] effects whose strip data stops changing
	TickOn  = "pawbar-tick"
	TickOff = "pawbar-idle"

	// bump when moduleSource or a Decl changes, it voids cached checks
	genVersion = 10

	manifestFile = "effects.json"
	manifestVer  = 6
	// ids are a byte in the strip, 0 is no effect
	maxEffects = 255
)

//go:embed pawbar_v1.slang
var librarySource []byte

//go:embed tick.slang
var tickSource []byte

// tickViewport keeps the tick pass to a corner of a, still a pixel or more
// on the smallest tooltip: vulkan rejects an empty viewport
var tickViewport = [4]float64{0, 0, 0.05, 0.1}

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
	_, _ = fmt.Fprintf(h, "%d\x00%d\x00%s\x00", genVersion, manifestVer, shader.LibKey())
	_, _ = fmt.Fprintf(h, "%d\x00", len(librarySource))
	h.Write(librarySource)
	for _, e := range list {
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%d\x00", e.Name, e.File, len(e.Source))
		h.Write(e.Source)
	}
	for _, name := range omitted {
		_, _ = fmt.Fprintf(h, "\x00omitted:%s", name)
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

// Install checks every effect, leaves out the ones that fail and writes the
// rest into one pipeline in o.Dir. An error means no pipeline at all; a
// failing effect is a Problem and the others still load.
func Install(o Options, list []Effect) (Result, error) {
	var res Result
	ok, initProblems := filterEffects(list)
	res.Problems = append(res.Problems, initProblems...)

	c, err := shader.NewChecker(filepath.Join(o.Cache, "lib"), o.Kitty, map[string][]byte{library: librarySource})
	if err != nil {
		return res, err
	}
	defer c.Close()

	candidates, quiet, problems := prepareAndVerify(c, o.Cache, o.Persist, ok)
	res.Problems = append(res.Problems, problems...)

	effects := make([]loaded, 0, len(candidates))
	files := fstest.MapFS{library: {Data: librarySource}}
	modules := []string{library}
	precompiled := map[string][]byte{}
	for _, cand := range candidates {
		effects = append(effects, cand.loaded)
		files[cand.modFile] = &fstest.MapFile{Data: cand.modSrc}
		modules = append(modules, cand.modFile)
		if len(cand.modBytes) > 0 {
			precompiled[strings.TrimSuffix(cand.modFile, ".slang")+".slang-module"] = cand.modBytes
		}
	}

	slots, bulk, pixels, history, animated := false, false, false, 0, false
	hasBg, hasBgPost := false, false
	for _, l := range effects {
		slots = slots || len(l.Decl.State) > 0
		bulk = bulk || l.Decl.HasBulk()
		pixels = pixels || l.Decl.Pixels
		history = max(history, l.Decl.History)
		animated = animated || l.Decl.Animated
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

	for name, b := range c.LibModules() {
		if name == "store.slang-module" && !store {
			continue
		}
		precompiled[name] = b
	}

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
	if animated && !slices.Contains(textures, "a") {
		textures = append([]string{"a"}, textures...)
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
	if animated {
		// the update pass, or nothing, overwrites what it leaves in a
		files[ticker] = &fstest.MapFile{Data: tickSource}
		tick := shader.Group{On: TickOn, Off: TickOff, Step: time.Millisecond, Output: "a", Viewport: tickViewport, Shaders: []string{ticker}}
		groups = append([]shader.Group{tick}, groups...)
	}

	pl := shader.Pipeline{
		Textures:    textures,
		Files:       files,
		Modules:     modules,
		Groups:      groups,
		Precompiled: precompiled,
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
	res.Set.ticks = animated
	if err := res.Set.save(filepath.Join(o.Dir, manifestFile)); err != nil {
		return res, err
	}
	return res, nil
}

// WarmCache precompiles and caches check results and .slang-module files for
// list into o.Cache without installing a pipeline.
func WarmCache(o Options, list []Effect) error {
	ok, _ := filterEffects(list)
	if len(ok) == 0 {
		return nil
	}
	c, err := shader.NewChecker(filepath.Join(o.Cache, "lib"), o.Kitty, map[string][]byte{library: librarySource})
	if err != nil {
		return err
	}
	defer c.Close()
	_, _, _ = prepareAndVerify(c, o.Cache, o.Persist, ok)
	return nil
}

func filterEffects(list []Effect) (ok []Effect, problems []Problem) {
	seen := map[string]bool{}
	for _, e := range list {
		switch {
		case !ValidName(e.Name):
			problems = append(problems, Problem{e.Name, e.File, errors.New("not a valid effect name")})
		case seen[e.Name]:
			problems = append(problems, Problem{e.Name, e.File, errors.New("another effect has this name")})
		case len(ok) == maxEffects:
			problems = append(problems, Problem{e.Name, e.File, fmt.Errorf("more than %d effects", maxEffects)})
		default:
			seen[e.Name] = true
			ok = append(ok, e)
		}
	}
	return ok, problems
}

type prepared struct {
	loaded
	checkPath string
	verified  bool
	quiet     bool
	err       error
	modFile   string
	modSrc    []byte
	modBytes  []byte
}

type cached struct {
	Error string `json:"error,omitempty"`
	Decl  Decl   `json:"decl"`
}

func checkCachePath(c *shader.Checker, cache string, e Effect) string {
	h := sha256.New()
	h.Write(c.Key())
	_, _ = fmt.Fprintf(h, "%d\x00", genVersion)
	h.Write([]byte(stubSource(e)))
	return filepath.Join(cache, "check", hex.EncodeToString(h.Sum(nil))+".json")
}

func modCachePath(c *shader.Checker, cache string, modSrc []byte) string {
	h := sha256.New()
	h.Write(c.Key())
	_, _ = fmt.Fprintf(h, "%d\x00", genVersion)
	h.Write(modSrc)
	return filepath.Join(cache, "mod", hex.EncodeToString(h.Sum(nil))+".slang-module")
}

func writeCheckCache(path string, decl Decl, err error) {
	var out cached
	if err != nil {
		out.Error = err.Error()
	} else {
		out.Decl = decl
	}
	b, merr := json.Marshal(out)
	if merr != nil {
		return
	}
	writeFileAtomic(path, b)
}

func writeFileAtomic(path string, data []byte) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
	}
}

// prepareAndVerify resolves decls, compiles per-effect .slang-module ir, and
// optimistically batch-links assembled passes. falls back to per-effect link
// isolation only when a batch link fails.
func prepareAndVerify(c *shader.Checker, cache string, persist bool, ok []Effect) (kept []prepared, quiet []string, problems []Problem) {
	prep := make([]prepared, len(ok))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, e := range ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			prep[i] = prepareOne(c, cache, persist, e)
		}()
	}
	wg.Wait()

	var candidates []prepared
	needVerify := false
	for _, p := range prep {
		if p.err != nil {
			problems = append(problems, Problem{p.Name, p.File, p.err})
			continue
		}
		if p.quiet {
			quiet = append(quiet, p.Name)
			continue
		}
		if !p.verified {
			needVerify = true
		}
		candidates = append(candidates, p)
	}
	if !needVerify || len(candidates) == 0 {
		return candidates, quiet, problems
	}

	if batchLink(c, candidates) == nil {
		for i := range candidates {
			if !candidates[i].verified {
				candidates[i].verified = true
				writeCheckCache(candidates[i].checkPath, candidates[i].Decl, nil)
			}
		}
		return candidates, quiet, problems
	}

	// batch link failed: bisect per unverified effect so broken ones drop out
	errs := make([]error, len(candidates))
	for i := range candidates {
		if candidates[i].verified {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			errs[i] = linkOne(c, candidates[i].loaded)
		}()
	}
	wg.Wait()

	kept = make([]prepared, 0, len(candidates))
	for i, cand := range candidates {
		if cand.verified {
			kept = append(kept, cand)
			continue
		}
		if errs[i] != nil {
			writeCheckCache(cand.checkPath, Decl{}, errs[i])
			problems = append(problems, Problem{cand.Name, cand.File, errs[i]})
			continue
		}
		cand.verified = true
		writeCheckCache(cand.checkPath, cand.Decl, nil)
		kept = append(kept, cand)
	}
	return kept, quiet, problems
}

func prepareOne(c *shader.Checker, cache string, persist bool, e Effect) prepared {
	p := prepared{
		loaded:    loaded{Effect: e},
		checkPath: checkCachePath(c, cache, e),
	}
	if b, err := os.ReadFile(p.checkPath); err == nil {
		var r cached
		if json.Unmarshal(b, &r) == nil {
			if r.Error != "" {
				p.err = errors.New(r.Error)
				return p
			}
			p.Decl = r.Decl
			p.verified = true
		}
	}

	if !p.verified {
		d, err := resolveDecl(c, e)
		if err != nil {
			writeCheckCache(p.checkPath, Decl{}, err)
			p.err = err
			return p
		}
		d.UsesClock = usesClock(e.Source)
		p.Decl = d
	}

	// update and Pixels run in the update pass, which needs persist. not a
	// problem: the effect is fine, this kitty is not
	if (p.Decl.Update || p.Decl.Pixels) && !persist {
		p.quiet = true
		return p
	}

	m := module(e.Name)
	p.modFile = m + ".slang"
	p.modSrc = []byte(moduleSource(e, p.Decl))
	modFile := m + ".slang-module"
	mPath := modCachePath(c, cache, p.modSrc)
	if b, err := os.ReadFile(mPath); err == nil && len(b) > 0 {
		if err := c.PutModule(modFile, b); err == nil {
			p.modBytes = b
			return p
		}
	}
	modBytes, err := c.CompileModule(p.modFile, p.modSrc)
	if err != nil {
		writeCheckCache(p.checkPath, Decl{}, err)
		p.err = err
		return p
	}
	writeFileAtomic(mPath, modBytes)
	p.modBytes = modBytes
	return p
}

func resolveDecl(c *shader.Checker, e Effect) (Decl, error) {
	if d, ok := builtinDecl(e.Name, e.Source); ok {
		return d, nil
	}
	if d, err, ok := parseDeclFast(e.Source); ok {
		return d, err
	}
	m := module(e.Name)
	refl, err := c.Reflect("chk_"+m+".slang", []byte(stubSource(e)), checkEntry)
	if err != nil {
		return Decl{}, err
	}
	_, update, pixels, hasMask, usesRects := shape(e.Source)
	d, err := parseDecl(refl, paramsVar, stateVar, update, pixels, hasMask)
	if err != nil {
		return Decl{}, err
	}
	d.UsesRects = usesRects
	return d, nil
}

func batchLink(c *shader.Checker, candidates []prepared) error {
	effects := make([]loaded, len(candidates))
	var needFx, needBg, needBgPost, needUpd bool
	var hasBg, hasBgPost bool
	history := 0
	for i, cand := range candidates {
		effects[i] = cand.loaded
		st := cand.Decl.EffectiveStage()
		switch st {
		case StageBg:
			hasBg = true
		case StageBgPost:
			hasBgPost = true
		}
		history = max(history, cand.Decl.History)
		if cand.verified {
			continue
		}
		if st == StageFx || st == StageFg || cand.Decl.HasMask {
			needFx = true
		}
		if st == StageBg {
			needBg = true
		}
		if st == StageBgPost {
			needBgPost = true
		}
		if len(cand.Decl.State) > 0 || cand.Decl.History > 0 || cand.Decl.Pixels {
			needUpd = true
		}
	}
	if needFx {
		src := dispatcherSource(effects, hasBg || hasBgPost, hasBgPost) + entrySource
		if err := c.Link("batch_fx.slang", []byte(src), checkEntry); err != nil {
			return err
		}
	}
	if needBg {
		src := bgSource(effects) + entrySource
		if err := c.Link("batch_bg.slang", []byte(src), checkEntry); err != nil {
			return err
		}
	}
	if needBgPost {
		src := bgPostSource(effects) + entrySource
		if err := c.Link("batch_bgp.slang", []byte(src), checkEntry); err != nil {
			return err
		}
	}
	if needUpd {
		src := updateSource(effects, history) + entrySource
		if err := c.Link("batch_upd.slang", []byte(src), checkEntry); err != nil {
			return err
		}
	}
	return nil
}

func linkOne(c *shader.Checker, l loaded) error {
	m := module(l.Name)
	st := l.Decl.EffectiveStage()
	if st == StageFx || st == StageFg || l.Decl.HasMask {
		if err := c.Link("lnk_"+m+".slang", []byte(linkSource(l)), checkEntry); err != nil {
			return err
		}
	}
	switch st {
	case StageBg:
		if err := c.Link("bg_"+m+".slang", []byte(linkBgSource(l)), checkEntry); err != nil {
			return err
		}
	case StageBgPost:
		if err := c.Link("bgp_"+m+".slang", []byte(linkBgPostSource(l)), checkEntry); err != nil {
			return err
		}
	}
	if len(l.Decl.State) > 0 || l.Decl.History > 0 || l.Decl.Pixels {
		if err := c.Link("upd_"+m+".slang", []byte(linkUpdateSource(l)), checkEntry); err != nil {
			return err
		}
	}
	return nil
}
