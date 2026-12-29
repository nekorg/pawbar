// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nekorg/pawbar/internal/module"
)

// Dirs are the folders plugins are looked for in, first match wins.
func Dirs(configPath string) []string {
	dirs := []string{filepath.Join(filepath.Dir(configPath), "plugins")}
	dirs = append(dirs, InstallDir())
	sys := os.Getenv("XDG_DATA_DIRS")
	if sys == "" {
		sys = "/usr/local/share:/usr/share"
	}
	for d := range strings.SplitSeq(sys, ":") {
		if filepath.IsAbs(d) {
			dirs = append(dirs, filepath.Join(d, "pawbar", "plugins"))
		}
	}
	return dirs
}

// InstallDir is where `plugin add` puts them.
func InstallDir() string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	return filepath.Join(data, "pawbar", "plugins")
}

// Found is a folder with a manifest in it.
type Found struct {
	Name     string
	Dir      string
	Manifest *Manifest
	Err      error
	// Record is nil for a plugin `plugin add` didn't install
	Record *Record
	// Hidden is the folder of the plugin that is used instead of this one
	Hidden string
}

// List is every plugin there is, the ones that lose to another included.
func List(configPath string) []Found { return look(Dirs(configPath)) }

func look(dirs []string) []Found {
	var all []Found
	from := map[string]string{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			// dotted ones are still being installed
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if _, err := os.Stat(filepath.Join(path, ManifestName)); err != nil {
				continue
			}
			m, err := Load(path)
			f := Found{Name: m.Name, Dir: path, Manifest: m, Err: err, Record: readRecord(path)}
			if f.Name == "" {
				// config can still say what's wrong with it
				f.Name = e.Name()
			}
			f.Hidden = from[f.Name]
			if f.Hidden == "" {
				from[f.Name] = path
			}
			all = append(all, f)
		}
	}
	return all
}

// Refresh looks for plugins again and makes them available as modules. It
// returns what is wrong with the ones it found, one line each. Nothing is
// started.
func Refresh(configPath string, pool *Pool) []string {
	var (
		defs     []module.Def
		problems []string
	)
	for _, f := range List(configPath) {
		if f.Hidden != "" {
			if dir := filepath.Dir(f.Dir); dir == filepath.Dir(f.Hidden) {
				problems = append(problems, f.Dir+": another plugin in "+dir+" is also called "+f.Name+", using "+f.Hidden)
			}
			continue
		}
		if f.Err != nil {
			problems = append(problems, f.Dir+": "+f.Err.Error())
			defs = append(defs, module.Def{Name: f.Name, Doc: "broken plugin", Plugin: &module.PluginDef{Dir: f.Dir, Rev: f.Manifest.Rev, Problem: f.Err.Error()}})
			continue
		}
		for _, w := range f.Manifest.Warnings {
			problems = append(problems, f.Dir+": "+w)
		}
		d := f.Manifest.Def(pool)
		if err := f.Manifest.Runnable(); err != nil {
			d.Plugin.Problem = err.Error()
		}
		defs = append(defs, d)
	}
	for _, d := range module.SetPlugins(defs) {
		problems = append(problems, d.Plugin.Dir+": "+d.Name+" is a built-in module, the plugin needs another name")
	}
	return problems
}
