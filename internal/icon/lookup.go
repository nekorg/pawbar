package icon

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/codelif/xdgicons"
)

var themes struct {
	sync.Mutex
	lookup, vector *xdgicons.IconLookup
}

func ResetTheme() {
	themes.Lock()
	themes.lookup, themes.vector = nil, nil
	themes.Unlock()
}

func lookup(vector bool) *xdgicons.IconLookup {
	themes.Lock()
	defer themes.Unlock()
	if themes.lookup == nil {
		themes.lookup = xdgicons.NewIconLookupWithConfig(xdgicons.LookupConfig{FallbackTheme: "Adwaita", Extensions: []string{"symbolic.png", "png", "svg"}})
	}
	if !vector {
		return themes.lookup
	}
	if themes.vector == nil {
		themes.vector = xdgicons.NewIconLookupWithConfig(xdgicons.LookupConfig{Theme: themes.lookup.Theme(), FallbackTheme: "Adwaita", Extensions: []string{"svg"}})
	}
	return themes.vector
}

func IsSymbolic(name string) bool {
	if filepath.IsAbs(name) {
		if strings.HasSuffix(name, ".symbolic.png") {
			return true
		}
		if !strings.HasSuffix(name, ".svg") {
			return false
		}
		name = strings.TrimSuffix(filepath.Base(name), ".svg")
	}
	return strings.HasSuffix(name, "-symbolic") || strings.HasSuffix(name, "-symbolic-rtl") || strings.HasSuffix(name, "-symbolic-ltr")
}

func Alternate(name string) string {
	if name == "" || strings.ContainsRune(name, '/') {
		return ""
	}
	for _, direction := range []string{"-rtl", "-ltr", ""} {
		if stem, ok := strings.CutSuffix(name, direction); ok {
			if regular, symbolic := strings.CutSuffix(stem, "-symbolic"); symbolic {
				return regular + direction
			}
			return stem + "-symbolic" + direction
		}
	}
	return ""
}

func RegularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// FileKey names what Load(path, size) returns, "" when there is no such file.
func FileKey(path string, size int) string {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return fmt.Sprintf("file:%q/%d/%d/%d", path, size, st.Size(), st.ModTime().UnixNano())
}

// size is logical. a fractional output needs the next density bucket.
type Request struct {
	Size  int
	Scale float64
}

func (r Request) density() int { return max(1, int(math.Ceil(r.Scale))) }

func (r Request) themed(names []string) string {
	found, _ := lookup(false).FindBestIcon(names, r.Size, r.density())
	if strings.HasSuffix(found.Path, ".png") && found.Size > 0 && found.Size*found.Scale < r.Size*r.density() {
		if vector, err := lookup(true).FindIcon(found.Name, r.Size, r.density()); err == nil && strings.HasPrefix(vector.Path, themeRoot(found.Path)) {
			return vector.Path
		}
	}
	return found.Path
}

func themeRoot(path string) string {
	for _, base := range xdgicons.GetBaseDirs() {
		if rest, ok := strings.CutPrefix(path, base+"/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			return filepath.Join(base, name) + "/"
		}
	}
	return filepath.Dir(path) + "/"
}

// preserve theme priority when a menu action has both variants.
func (r Request) Menu(name string) []string {
	if name == "" {
		return nil
	}
	if filepath.IsAbs(name) {
		return []string{name}
	}
	if strings.ContainsRune(name, '/') {
		return nil
	}
	a, b := name, Alternate(name)
	if !IsSymbolic(name) {
		a, b = b, a
	}
	chosen := r.themed([]string{a, b})
	if chosen == "" {
		return nil
	}
	if strings.HasPrefix(filepath.Base(chosen), b+".") {
		b = a
	}
	paths := []string{chosen}
	if other := r.themed([]string{b}); other != "" && other != chosen {
		paths = append(paths, other)
	}
	return paths
}

// item directories are private to one sni item.
func (r Request) Local(dir, name string) []string {
	if name == "" || !filepath.IsAbs(dir) || strings.ContainsRune(name, '/') {
		return nil
	}
	var paths []string
	add := func(folder string) {
		for _, ext := range []string{".svg", ".symbolic.png", ".png"} {
			p := filepath.Join(folder, name+ext)
			if RegularFile(p) {
				paths = append(paths, p)
			}
		}
	}
	add(dir)
	if len(paths) > 0 {
		return paths
	}
	root := filepath.Join(dir, "hicolor")
	if filepath.Base(dir) == "hicolor" {
		root = dir
	}
	dirs, _ := os.ReadDir(root)
	type match struct {
		path     string
		distance int
	}
	var matches []match
	for _, d := range dirs {
		var w, h int
		dist := 0
		if d.Name() != "scalable" {
			if n, _ := fmt.Sscanf(d.Name(), "%dx%d", &w, &h); n != 2 || w != h {
				continue
			}
			dist = int(math.Abs(float64(w - r.Size*r.density())))
		}
		matches = append(matches, match{filepath.Join(root, d.Name()), dist})
	}
	slices.SortStableFunc(matches, func(a, b match) int { return a.distance - b.distance })
	for _, m := range matches {
		subdirs, _ := os.ReadDir(m.path)
		for _, d := range subdirs {
			add(filepath.Join(m.path, d.Name()))
		}
		if len(paths) > 0 {
			break
		}
	}
	return paths
}

func (r Request) Exact(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	if name == "" || strings.ContainsRune(name, '/') {
		return ""
	}
	return r.themed([]string{name})
}
