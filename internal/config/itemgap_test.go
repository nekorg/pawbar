// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"strings"
	"testing"

	"github.com/nekorg/pawbar/pkg/module"
)

func TestItemGapEntry(t *testing.T) {
	bar := mustClean(t, `
right:
  - tclock: { gap: " | ", fg: "#ff0000" }
  - tclock: { gap: { format: "/", fg: "#00ff00" } }
  - tclock
`)
	g := bar.Right[0].Gap
	if len(g) != 1 || g[0].Text != " | " || g[0].Style.Foreground != module.MustColor("#ff0000").Go() {
		t.Errorf("text form takes the entry's colors: %+v", g)
	}
	g = bar.Right[1].Gap
	if len(g) != 1 || g[0].Text != "/" || g[0].Style.Foreground != module.MustColor("#00ff00").Go() {
		t.Errorf("mapping form: %+v", g)
	}
	if bar.Right[2].Gap != nil {
		t.Errorf("no gap set: %+v", bar.Right[2].Gap)
	}
}

func TestItemGapErrors(t *testing.T) {
	for src, want := range map[string]string{
		"right:\n  - tclock: { gap: { format: x, fg: \"@prev\" } }\n": "don't work in a module's own gap",
		"right:\n  - tclock: { gap: \"[on @next]x[/]\" }\n":           "don't work in a module's own gap",
		"right:\n  - tclock: { gap: { format: \"{time}\" } }\n":       "placeholder",
		"right:\n  - tclock: { gap: [x] }\n":                          "gap",
	} {
		_, issues := compileString(t, src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), want) {
			t.Errorf("%q: %v, want %q", src, issues.Err(), want)
		}
	}
}
