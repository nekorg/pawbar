// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"strings"
	"testing"
	"time"

	"github.com/nekorg/pawbar/internal/module"
	"go.rockorager.dev/vaxis"
)

func TestNestedGroupCompilationAndInheritance(t *testing.T) {
	if _, ok := module.Lookup("grptest"); !ok {
		module.Register(module.Def{
			Name: "grptest",
			New:  func() module.Instance { return nil },
		})
	}
	src := `
bar:
  motion: {spring: {stiffness: 300, damping: 25}}
  effects:
    pill: { fill: "@base" }
theme:
  vars:
    base: "#1e1e2e"
    text: "#cdd6f4"
    accent: "#89b4fa"
left:
  - group:
      id: outer
      fg: "@text"
      padding: "8px"
      gap: 1
      priority: 10
      cursor: pointer
      effects:
        pill: { fill: "@base", radius: 10 }
      modules:
        - grptest:
            format: "A"
        - group:
            id: inner_drawer
            fg: "@accent"
            drawer:
              reveal: hover
              leader: last
              hide_delay: 250ms
            modules:
              - grptest:
                  format: "B"
              - grptest:
                  format: "C"
                  priority: 50
`
	f, issues := Load([]byte(src), "test.yaml")
	if len(issues) != 0 {
		t.Fatalf("load issues: %v", issues)
	}
	bar, ci := Compile(f)
	if len(ci) != 0 {
		t.Fatalf("compile issues: %v", ci)
	}
	if bar.Settings.Effects == nil || bar.Settings.Effects.Items["pill"].Params["fill"].Color != "#1e1e2e" {
		t.Fatalf("bar.effects = %+v", bar.Settings.Effects)
	}
	if bar.Settings.Motion.Spring.Stiffness != 300 || bar.Settings.Motion.Spring.DampingValue() != 25 {
		t.Fatalf("spring = (%v, %v)", bar.Settings.Motion.Spring.Stiffness, bar.Settings.Motion.Spring.DampingValue())
	}
	if len(bar.Left) != 3 {
		t.Fatalf("flattened left slots = %d, want 3", len(bar.Left))
	}
	if len(bar.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(bar.Groups))
	}

	outer, inner := bar.Groups[0], bar.Groups[1]
	if outer.Name != "outer" || outer.FirstSlot != 0 || outer.LastSlot != 3 || outer.Parent != 0 {
		t.Fatalf("outer = %+v", outer)
	}
	if inner.Name != "inner_drawer" || inner.Parent != outer.ID || inner.FirstSlot != 1 || inner.LastSlot != 3 {
		t.Fatalf("inner = %+v", inner)
	}
	if inner.Drawer == nil || inner.Drawer.Reveal != "hover" || inner.Drawer.Leader != "last" || inner.Drawer.HideDelay.Go() != 250*time.Millisecond {
		t.Fatalf("drawer = %+v", inner.Drawer)
	}
	if inner.LeaderFirst != 2 || inner.LeaderLast != 3 {
		t.Fatalf("leader range = [%d, %d), want [2, 3)", inner.LeaderFirst, inner.LeaderLast)
	}

	// slot 0 inherits outer fg, cursor, priority 10
	if bar.Left[0].Priority != 10 || bar.Left[0].Table.ResolveBlock(nil).Shape() != vaxis.MouseShape("pointer") {
		t.Fatalf("slot 0 priority=%d shape=%v", bar.Left[0].Priority, bar.Left[0].Table.ResolveBlock(nil).Shape())
	}
	if len(bar.Left[0].Groups) != 1 || bar.Left[0].Groups[0] != outer.ID {
		t.Fatalf("slot 0 groups = %v", bar.Left[0].Groups)
	}
	// slot 1 inherits outer -> inner chain, inner fg, outer priority 10
	if len(bar.Left[1].Groups) != 2 || bar.Left[1].Groups[0] != outer.ID || bar.Left[1].Groups[1] != inner.ID {
		t.Fatalf("slot 1 groups = %v", bar.Left[1].Groups)
	}
	if bar.Left[1].Priority != 10 {
		t.Fatalf("slot 1 priority = %d, want 10", bar.Left[1].Priority)
	}
	// slot 2 overrides priority to 50
	if bar.Left[2].Priority != 50 {
		t.Fatalf("slot 2 priority = %d, want 50", bar.Left[2].Priority)
	}
}

func TestDynamicEffectValYAML(t *testing.T) {
	if _, ok := module.Lookup("grptest"); !ok {
		module.Register(module.Def{
			Name: "grptest",
			New:  func() module.Instance { return nil },
		})
	}
	src := `
left:
  - grptest:
      format: "x"
      effects:
        meter:
          level: "{pct / 100}"
          tint: "{pct < 20 ? '@red' : '@green'}"
`
	f, issues := Load([]byte(src), "test.yaml")
	if len(issues) != 0 {
		t.Fatalf("load issues: %v", issues)
	}
	bar, ci := Compile(f)
	if len(ci) != 0 {
		t.Fatalf("compile issues: %v", ci)
	}
	m := bar.Left[0].Table.ResolveBlock(nil).Effects.Items["meter"]
	if !m.Params["level"].IsDynamic() || !m.Params["tint"].IsDynamic() {
		t.Fatalf("expected dynamic EffectVals: %+v", m.Params)
	}

	bad := `
left:
  - grptest:
      format: "x"
      effects:
        meter:
          level: "{pct +}"
`
	bf, _ := Load([]byte(bad), "bad.yaml")
	if _, bci := Compile(bf); len(bci) == 0 {
		t.Fatal("expected compile issue for broken expression")
	}
}

func TestDrawerToggle(t *testing.T) {
	if _, ok := module.Lookup("grptest"); !ok {
		module.Register(module.Def{Name: "grptest", New: func() module.Instance { return nil }})
	}
	load := func(drawer string) (*Group, Issues) {
		t.Helper()
		f, issues := Load([]byte("left:\n  - group:\n      drawer: "+drawer+"\n      modules: [grptest, grptest]\n"), "")
		if len(issues) != 0 {
			return nil, issues
		}
		bar, ci := Compile(f)
		if len(bar.Groups) == 0 {
			return nil, ci
		}
		return bar.Groups[0], ci
	}
	g, issues := load("click")
	if len(issues) != 0 || g.Drawer == nil || g.Drawer.Reveal != "click" || g.Drawer.Leader != "first" {
		t.Fatalf("shorthand: %+v %v", g, issues.Err())
	}
	g, issues = load("{leader: last}")
	if len(issues) != 0 || g.Drawer == nil || g.Drawer.Reveal != "hover" || g.Drawer.Leader != "last" ||
		g.Drawer.HideDelay.Go() != DefaultDrawerHideDelay {
		t.Fatalf("mapping: %+v %v", g, issues.Err())
	}
	if g, issues = load("false"); len(issues) != 0 || g.Drawer != nil {
		t.Fatalf("false: %+v %v", g, issues.Err())
	}
	if g, issues = load("{enabled: false, reveal: click}"); len(issues) != 0 || g.Drawer != nil {
		t.Fatalf("enabled false: %+v %v", g, issues.Err())
	}
	for _, bad := range []string{"none", "~", "sideways", "{reveal: sideways}", "{hide_delay: 300}"} {
		if _, issues := load(bad); len(issues) == 0 {
			t.Errorf("drawer: %s accepted", bad)
		}
	}
}

func TestNegativePaddingRejected(t *testing.T) {
	if _, ok := module.Lookup("grptest"); !ok {
		module.Register(module.Def{Name: "grptest", New: func() module.Instance { return nil }})
	}
	for _, src := range []string{
		"left:\n  - grptest: {padding: [0, -1]}\n",
		"left:\n  - group: {padding: \"-2px\", modules: [grptest]}\n",
	} {
		f, issues := Load([]byte(src), "test.yaml")
		if len(issues) != 0 {
			t.Fatalf("load issues: %v", issues)
		}
		_, issues = Compile(f)
		found := false
		for _, is := range issues {
			if strings.HasSuffix(is.Path, ".padding") {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: no padding issue in %+v", src, issues)
		}
	}
}
