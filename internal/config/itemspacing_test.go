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

func TestItemSpacingEntry(t *testing.T) {
	bar := mustClean(t, `
bar:
  layout: { gap: 3, separator: "|", gap_hit: 0.2 }
right:
  - tclock: { gap: 1, separator: " | ", fg: "#ff0000" }
  - tclock: { separator: { format: "/", fg: "#00ff00" }, gap_hit: 0 }
  - tclock
`)
	j := bar.Right[0].Items
	if j.Gap != (module.Length{Value: 1}) || len(j.Sep) != 1 || j.Sep[0].Text != " | " || j.Sep[0].Style.Foreground != module.MustColor("#ff0000").Go() {
		t.Errorf("text form takes the entry's colors: %+v", j)
	}
	j = bar.Right[1].Items
	if len(j.Sep) != 1 || j.Sep[0].Text != "/" || j.Sep[0].Style.Foreground != module.MustColor("#00ff00").Go() || j.GapHit != 0 {
		t.Errorf("mapping form: %+v", j)
	}
	if j := bar.Right[2].Items; !j.Empty() || j.GapHit != DefaultGapHit {
		t.Errorf("items never inherit the side's spacing: %+v", j)
	}
}

func TestItemSpacingErrors(t *testing.T) {
	for src, want := range map[string]string{
		"right:\n  - tclock: { separator: { format: x, fg: \"@prev\" } }\n": "don't work in a module's own separator",
		"right:\n  - tclock: { separator: \"[on @next]x[/]\" }\n":           "don't work in a module's own separator",
		"right:\n  - tclock: { separator: { format: \"{time}\" } }\n":       "placeholder",
		"right:\n  - tclock: { gap: \" \" }\n":                              "a divider goes in `separator`",
	} {
		_, issues := compileString(t, src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), want) {
			t.Errorf("%q: %v, want %q", src, issues.Err(), want)
		}
	}
}

func TestItemCascade(t *testing.T) {
	bar := mustClean(t, `
theme:
  defaults:
    padding: [0, 1]
    states: {hover: {bold: true}}
  modules:
    titems:
      item:
        states: {active: {italic: true}}
right:
  - titems:
      states:
        hot: {when: "states.hover", dim: true}
      item:
        padding: 5px
        effects: {spring: false}
        states:
          active: {underline: true}
          high: {when: "num > 3", bold: true}
`)
	box := bar.Right[0].Table
	item := box.Item()
	if item == nil {
		t.Fatal("no item table")
	}
	if on, err := box.WhenStates([]string{"hover"}, nil); err != nil || len(on) != 1 || on[0] != "hot" {
		t.Fatalf("box states = %v, %v", on, err)
	}
	if on, err := item.WhenStates(nil, module.P{"num": 4}); err != nil || len(on) != 1 || on[0] != "high" {
		t.Fatalf("item states = %v, %v", on, err)
	}
	b := box.ResolveBlock([]string{"hover"})
	if b.Bold == nil || !*b.Bold || b.Pad().Left.Value != 1 || b.ForItems().Padding != nil {
		t.Errorf("box defaults = %+v", b)
	}
	i := item.ResolveBlock([]string{"active", "hover"})
	if i.Bold != nil || i.Italic == nil || !*i.Italic || i.Underline == nil || i.Pad().Top != (module.Length{Value: 5, Px: true}) {
		t.Errorf("item cascade = %+v", i)
	}
}

func TestItemScopeErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`right: [{titems: {states: {active: {bold: true}}}}]`, "item.states"},
		{`right: [{tclock: {item: {padding: 1}}}]`, `unknown key "item"`},
		{`right: [{titems: {states: {high: {when: "num > 3"}}}}]`, "item.states"},
		{`right: [{titems: {effects: {spring: false}}}]`, "item.effects"},
		{`right: [{titems: {effects: spring}}]`, "item.effects"},
		{`right: [{titems: {states: {active: ~}}}]`, "item.states"},
		{`theme: {modules: {titems: {states: {active: {bold: true}}}}}
right: [titems]`, "theme.modules.titems.item.states"},
		{`theme: {modules: {titems: {effects: {spring: false}}}}
right: [titems]`, "item.effects"},
	} {
		_, issues := compileString(t, c.src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), c.want) {
			t.Errorf("%s: want %q, got %v", c.src, c.want, issues.Err())
		}
	}
}
