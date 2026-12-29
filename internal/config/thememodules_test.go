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

func fgIs(b module.Block, want string) bool {
	return b.Fg != nil && b.Fg.Go() == module.MustColor(want).Go()
}

func TestThemeModulesCascade(t *testing.T) {
	bar := mustClean(t, `
theme:
  defaults:
    fg: "#111111"
    states:
      hover: { fg: "#222222" }
  modules:
    tvolume:
      fg: "#333333"
      states:
        hover: { fg: "#444444" }
        muted: { fg: "#555555" }
right:
  - tclock
  - tvolume
  - group:
      fg: "#666666"
      modules: [tvolume]
  - tvolume: { fg: "#777777" }
`)
	clock, vol, grouped, entry := bar.Right[0], bar.Right[1], bar.Right[2], bar.Right[3]
	cases := []struct {
		name   string
		inst   *Instance
		states []string
		want   string
	}{
		{"other modules keep theme.defaults", clock, nil, "#111111"},
		{"theme.modules beats theme.defaults", vol, nil, "#333333"},
		{"per-state too", vol, []string{HoverState}, "#444444"},
		{"states only theme.modules knows about", vol, []string{"muted"}, "#555555"},
		{"a group beats theme.modules", grouped, nil, "#666666"},
		{"the entry beats everything", entry, nil, "#777777"},
	}
	for _, c := range cases {
		if b := c.inst.Table.ResolveBlock(c.states); !fgIs(b, c.want) {
			t.Errorf("%s: fg %+v, want %s", c.name, b.Fg, c.want)
		}
	}
}

func TestThemeModulesIssues(t *testing.T) {
	_, issues := compileString(t, `
theme:
  modules:
    tvolum: { fg: red }
    group: { fg: red }
    tclock: { tick: 1s }
right: [tclock]
`)
	text := issues.Err().Error()
	for _, want := range []string{`unknown module "tvolum"`, `did you mean "tvolume"`, `unknown module "group"`, `"tick"`} {
		if !strings.Contains(text, want) {
			t.Errorf("issues lack %q:\n%s", want, text)
		}
	}
}

func TestThemeModulesPerOutput(t *testing.T) {
	bar, issues := compileFor(t, `
theme:
  modules:
    tvolume: { fg: "#333333", bold: true }
right: [tvolume]
outputs:
  HDMI-A-1:
    theme:
      modules:
        tvolume: { fg: "#888888" }
`, "HDMI-A-1")
	if len(issues) > 0 {
		t.Fatal(issues.Err())
	}
	b := bar.Right[0].Table.ResolveBlock(nil)
	if !fgIs(b, "#888888") {
		t.Errorf("output override fg %+v", b.Fg)
	}
	if b.Bold == nil || !*b.Bold {
		t.Errorf("base keys the output did not mention were lost")
	}
}
