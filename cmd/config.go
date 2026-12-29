// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nekorg/pawbar/internal/app"
	"github.com/nekorg/pawbar/internal/config"
)

// outputList is --output, repeated or comma-separated.
type outputList []string

// sel turns the flag into an output selection, nil when unset so the
// config decides.
func (o outputList) sel() *config.OutputSel {
	if len(o) == 0 {
		return nil
	}
	s := &config.OutputSel{}
	for _, name := range o {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		switch name {
		case "all":
			return &config.OutputSel{All: true}
		case "none":
			return &config.OutputSel{}
		default:
			s.Names = append(s.Names, name)
		}
	}
	return s
}

func configPath() string {
	if cfgFlag != "" {
		return cfgFlag
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "pawbar", "pawbar.yaml")
}

// checkConfig validates the config and reports every issue; exit status 1
// when any exist. Every per-output section is compiled too: a bar that only
// exists on the second monitor must still be checkable from the first.
func checkConfig() int {
	path := configPath()
	f, issues := app.ReadConfig(path)
	_, ci := config.Compile(f)
	issues = append(issues, ci...)
	issues = append(issues, app.CheckEffects(f, path)...)
	for _, issue := range issues {
		fmt.Fprintf(os.Stderr, "%s:%s\n", path, issue.Error())
	}
	bad := len(issues) > 0
	for _, p := range app.PluginProblems() {
		fmt.Fprintf(os.Stderr, "plugins: %s\n", p)
	}

	for _, name := range f.OutputNames() {
		_, oi := config.Compile(f.For(name))
		for _, issue := range oi {
			// Issues from the shared base document were reported above.
			if slices.ContainsFunc(ci, func(c config.Issue) bool { return c == issue }) {
				continue
			}
			bad = true
			fmt.Fprintf(os.Stderr, "%s:%s: %s\n", path, name, issue.Error())
		}
	}

	// a missing slangc is the machine, not the config: report, do not fail
	if f.Bar.Shaders.On {
		if _, err := app.ShaderProblem(f.Bar.Kitty); err != nil {
			fmt.Fprintf(os.Stderr, "shaders: %v. shader effects are off\n", err)
		} else {
			fmt.Println("shaders: OK")
		}
	}

	if bad {
		return 1
	}
	fmt.Printf("%s: OK\n", path)
	return 0
}
