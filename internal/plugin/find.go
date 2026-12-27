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

	"github.com/nekorg/pawbar/pkg/module"
)

// Dirs are the folders plugins are looked for in, first match wins.
func Dirs(configPath string) []string {
	dirs := []string{filepath.Join(filepath.Dir(configPath), "plugins")}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	dirs = append(dirs, filepath.Join(data, "pawbar", "plugins"))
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

// Refresh looks for plugins again and makes them available as modules. It
// returns what is wrong with the ones it found, one line each. Nothing is
// started.
func Refresh(configPath string, pool *Pool) []string {
	var (
		defs     []module.Def
		problems []string
		from     = map[string]string{}
	)
	for _, dir := range Dirs(configPath) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		inDir := map[string]bool{}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if _, err := os.Stat(filepath.Join(path, ManifestName)); err != nil {
				continue
			}
			m, err := Load(path)
			name := m.Name
			if name == "" {
				// config can still say what's wrong with it
				name = e.Name()
			}
			if inDir[name] {
				problems = append(problems, path+": another plugin in "+dir+" is also called "+name+", using "+from[name])
				continue
			}
			if from[name] != "" {
				continue
			}
			from[name], inDir[name] = path, true
			if err != nil {
				problems = append(problems, path+": "+err.Error())
				defs = append(defs, module.Def{Name: name, Doc: "broken plugin", Plugin: &module.PluginDef{Dir: path, Rev: m.Rev, Problem: err.Error()}})
				continue
			}
			for _, w := range m.Warnings {
				problems = append(problems, path+": "+w)
			}
			d := m.Def(pool)
			if err := m.Runnable(); err != nil {
				d.Plugin.Problem = err.Error()
			}
			defs = append(defs, d)
		}
	}
	for _, d := range module.SetPlugins(defs) {
		problems = append(problems, d.Plugin.Dir+": "+d.Name+" is a built-in module, the plugin needs another name")
	}
	return problems
}
