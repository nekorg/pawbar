// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"bufio"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/nekorg/pawbar/internal/config"
)

// kittyConf is what the instance reads from kitty.conf and the overrides,
// includes followed the way kitty follows them. geninclude is skipped: kitty
// already runs the script, pawbar running it again could do anything.
type kittyConf struct {
	vals map[string][]string
	// files is every config file read, kitty.conf first even when missing
	files []string
	seen  map[string]bool
}

var kittyKey = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_-]*)\s+(.+)$`)

func readKittyConf(k config.KittySettings) kittyConf {
	c := kittyConf{vals: map[string][]string{}, seen: map[string]bool{}}
	if p := kittyConfigPath(k); p != "" {
		c.files = append(c.files, p)
		c.parseFile(p)
	}
	for _, o := range k.Overrides {
		key, v, ok := strings.Cut(o, "=")
		if !ok {
			key, v, ok = strings.Cut(o, " ")
		}
		if ok {
			key = strings.TrimSpace(key)
			c.vals[key] = append(c.vals[key], strings.TrimSpace(v))
		}
	}
	return c
}

func (c *kittyConf) parseFile(p string) {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if c.seen[p] {
		return
	}
	c.seen[p] = true
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	if !slices.Contains(c.files, p) {
		c.files = append(c.files, p)
	}
	c.parse(f, filepath.Dir(p))
}

func (c *kittyConf) parse(r io.Reader, base string) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		m := kittyKey.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key, val := m[1], m[2]
		switch key {
		case "include":
			c.parseFile(includePath(base, val))
		case "globinclude":
			for _, p := range globFrom(base, expandInclude(val)) {
				c.parseFile(p)
			}
		case "envinclude":
			pat := expandInclude(val)
			for _, kv := range os.Environ() {
				name, v, _ := strings.Cut(kv, "=")
				if ok, _ := path.Match(pat, name); ok {
					c.parse(strings.NewReader(v), base)
				}
			}
		case "geninclude":
		default:
			c.vals[key] = append(c.vals[key], val)
		}
	}
}

// get is the last value for key, empty when unset.
func (c kittyConf) get(key string) string {
	if v := c.vals[key]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

// opacity is background_opacity as kitty parses it: clamped to 0..1, lines
// that aren't numbers ignored, 1 when unset.
func (c kittyConf) opacity() float64 {
	op := 1.0
	for _, v := range c.vals["background_opacity"] {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && !math.IsNaN(f) {
			op = max(0, min(f, 1))
		}
	}
	return op
}

func expandInclude(v string) string {
	v = strings.TrimSpace(v)
	if v == "~" || strings.HasPrefix(v, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			v = home + v[1:]
		}
	}
	v = strings.ReplaceAll(v, "$$", "\x00")
	v = os.Expand(v, func(name string) string {
		if name == "KITTY_OS" {
			return "linux"
		}
		if val, ok := os.LookupEnv(name); ok {
			return val
		}
		return "${" + name + "}"
	})
	return strings.ReplaceAll(v, "\x00", "$")
}

func includePath(base, v string) string {
	v = expandInclude(v)
	if !filepath.IsAbs(v) {
		v = filepath.Join(base, v)
	}
	return v
}

// globFrom lists files under base matching pattern, sorted, with ** for any
// number of directories like kitty's pathlib glob
func globFrom(base, pattern string) []string {
	if !strings.Contains(pattern, "**") {
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(base, pattern)
		}
		out, _ := filepath.Glob(pattern)
		slices.Sort(out)
		return out
	}
	pat := strings.Split(filepath.ToSlash(pattern), "/")
	var out []string
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err == nil && globMatch(pat, strings.Split(filepath.ToSlash(rel), "/")) {
			out = append(out, p)
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func globMatch(pat, parts []string) bool {
	if len(pat) == 0 {
		return len(parts) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(parts); i++ {
			if globMatch(pat[1:], parts[i:]) {
				return true
			}
		}
		return false
	}
	if len(parts) == 0 {
		return false
	}
	ok, _ := path.Match(pat[0], parts[0])
	return ok && globMatch(pat[1:], parts[1:])
}

// inheritedOpacity is kitty.conf's background_opacity, which the bar, menus
// and tooltips take when pawbar.yaml doesn't set one. catchers stay at 0.
var inheritedOpacity atomic.Pointer[float64]

func setInheritedOpacity(v float64) { inheritedOpacity.Store(&v) }

func kittyOpacity() float64 {
	if p := inheritedOpacity.Load(); p != nil {
		return *p
	}
	return 1
}
