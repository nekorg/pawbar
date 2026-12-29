// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

type plugOpts struct {
	Work int `yaml:"work"`
	Tick int `yaml:"tick"`
}

func plug(rev, problem string) module.Def {
	return module.Def{
		Name: "plug", New: func() module.Instance { return nil },
		Options:  func() any { return &plugOpts{} },
		Defaults: []byte("format: hi " + rev + "\nwork: 1\ntick: 1\n"),
		Plugin:   &module.PluginDef{Rev: rev, Problem: problem, Fixed: []string{"work"}},
	}
}

func compilePlug(t *testing.T, yaml string) (*Bar, string) {
	t.Helper()
	f, issues := Load([]byte(yaml), "")
	bar, ci := Compile(f)
	var all []string
	for _, i := range append(issues, ci...) {
		all = append(all, i.Error())
	}
	return bar, strings.Join(all, "\n")
}

func TestPluginEntries(t *testing.T) {
	t.Cleanup(func() { module.SetPlugins(nil) })
	module.SetPlugins([]module.Def{plug("1", "")})

	bar, issues := compilePlug(t, "left:\n  - plug\n  - plug\n  - plug: { work: 2, states: { hover: { tick: 3 } } }\n")
	if issues != "" {
		t.Fatal(issues)
	}
	a, b, c := bar.Left[0], bar.Left[1], bar.Left[2]
	if a.Entry == b.Entry || a.Entry == c.Entry {
		t.Error("every entry needs its own key")
	}
	again, _ := compilePlug(t, "right: [plug]\n")
	if again.Right[0].Entry != a.Entry {
		t.Error("the same entry on another bar should have the same key")
	}

	if _, issues = compilePlug(t, "left:\n  - plug: { states: { hover: { work: 3 } } }\n"); !strings.Contains(issues, `can't change "work" while it runs`) {
		t.Errorf("issues = %q", issues)
	}

	// an edited manifest replaces the old defaults and counts as a change
	module.SetPlugins([]module.Def{plug("2", "")})
	edited, _ := compilePlug(t, "left: [plug]\n")
	if edited.Left[0].Hash == a.Hash {
		t.Error("same hash for another manifest")
	}
	if s := edited.Left[0].Table.ResolveBlock(nil).Format.String(); s != "hi 2" {
		t.Errorf("format = %q", s)
	}

	module.SetPlugins([]module.Def{plug("2", "needs python3")})
	broken, issues := compilePlug(t, "left: [plug]\n")
	if broken.Left[0].Err == nil || !strings.Contains(issues, `plugin "plug": needs python3`) {
		t.Errorf("issues = %q", issues)
	}
	module.SetPlugins(nil)
	if _, issues = compilePlug(t, "left: [plug]\n"); !strings.Contains(issues, "unknown module") {
		t.Errorf("issues = %q", issues)
	}
}
