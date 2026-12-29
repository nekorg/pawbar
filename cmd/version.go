// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	"github.com/nekorg/katnip/shader"
	"github.com/nekorg/pawbar/internal/app"
)

// version is stamped by the Makefile; empty falls back to go's build info
var version string

var (
	baseKitty     = [3]int{0, 42, 2}
	detailedKitty = [3]int{1, 0, 0}
)

type buildStamp struct {
	version, commit, date string
	dirty                 bool
}

func readStamp() buildStamp {
	s := buildStamp{version: version}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		if s.version == "" {
			s.version = "(devel)"
		}
		return s
	}
	if s.version == "" {
		s.version = bi.Main.Version
	}
	for _, kv := range bi.Settings {
		switch kv.Key {
		case "vcs.revision":
			s.commit = kv.Value[:min(len(kv.Value), 7)]
		case "vcs.time":
			if t, err := time.Parse(time.RFC3339, kv.Value); err == nil {
				s.date = t.UTC().Format("2006-01-02")
			}
		case "vcs.modified":
			s.dirty = kv.Value == "true"
		}
	}
	return s
}

func (s buildStamp) String() string {
	var extra []string
	if s.commit != "" {
		c := s.commit
		if s.dirty {
			c += "+dirty"
		}
		extra = append(extra, c)
	}
	if s.date != "" {
		extra = append(extra, s.date)
	}
	line := "pawbar " + s.version
	if len(extra) > 0 {
		line += " (" + strings.Join(extra, ", ") + ")"
	}
	return line
}

// versionCmd is the slow sibling of --version: it asks kitty what it can do
type versionCmd struct{}

func (versionCmd) Run(ctx *kong.Context) error {
	stdout := ctx.Stdout
	_, _ = fmt.Fprintln(stdout, readStamp())
	kittyCmd := ""
	if f, issues := app.ReadConfig(configPath()); !issues.Fatal() {
		kittyCmd = f.Bar.Kitty.Command
	}
	if kittyCmd == "" {
		kittyCmd = "kitty"
	}
	info, err := app.ProbeKitty(kittyCmd)
	v := info.Version
	if v == ([3]int{}) {
		_, _ = fmt.Fprintf(stdout, "kitty: %v\n", err)
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "kitty %d.%d.%d (%s)\n", v[0], v[1], v[2], kittyCmd)
	tier := func(name string, ok bool, why string) {
		state := "yes"
		if !ok {
			state = "no, " + why
		}
		_, _ = fmt.Fprintf(stdout, "  %-18s %s\n", name, state)
	}
	atLeast := func(min [3]int) bool { return slices.Compare(v[:], min[:]) >= 0 }

	tier("bar and menus", atLeast(baseKitty), "needs kitty 0.42.2")
	shaders := err == nil
	why := "needs kitty 0.49"
	if errors.Is(err, shader.ErrNoSlangc) {
		why = "slangc not found, install shader-slang (or set SLANGC)"
	} else if err != nil && !errors.Is(err, shader.ErrOldKitty) {
		why = err.Error()
	}
	tier("shader effects", shaders, why)
	persist := info.PersistPerWindow()
	why = "needs a kitty newer than 0.51.1"
	if on, forced := app.PersistOverride(); forced {
		persist, why = on, "forced off by --kitty-persist"
	}
	if !shaders {
		why = "needs shader effects"
	}
	tier("stateful effects", shaders && persist, why)
	tier("detailed mouse", atLeast(detailedKitty), "needs kitty 1.0")
	return nil
}
