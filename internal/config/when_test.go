// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

func TestWhenStates(t *testing.T) {
	bar := mustClean(t, `
theme:
  modules:
    tvolume:
      states:
        loud: { when: "vol > 80", fg: "#111111" }
right:
  - tvolume:
      states:
        picked: { fg: "#333333" }
        quiet_muted: { when: "states.muted && vol < 10", bold: true }
        loud: { fg: "#222222" }
`)
	tb := bar.Right[0].Table
	want := []string{"muted", "loud", "quiet_muted", "picked", HoverState, PressedState}
	if !slices.Equal(tb.States(), want) {
		t.Fatalf("order %v, want %v", tb.States(), want)
	}
	for _, c := range []struct {
		active []string
		data   module.P
		want   []string
	}{
		{nil, module.P{"vol": 90}, []string{"loud"}},
		{nil, module.P{"vol": 5}, nil},
		{[]string{"muted"}, module.P{"vol": 5}, []string{"quiet_muted"}},
		{[]string{"muted"}, nil, nil},
	} {
		got, err := tb.WhenStates(c.active, c.data)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%v %v: got %v %v, want %v", c.active, c.data, got, err, c.want)
		}
	}
	// the entry styles a state theme.modules switches
	b := tb.ResolveBlock([]string{"loud"})
	if !fgIs(b, "#222222") {
		t.Errorf("loud fg %+v", b.Fg)
	}
	if !tb.IsWhen("loud") || tb.IsWhen("picked") {
		t.Errorf("IsWhen wrong")
	}
}

func TestWhenEntryOverridesTheme(t *testing.T) {
	bar := mustClean(t, `
theme:
  modules:
    tvolume:
      states:
        loud: { when: "vol > 80" }
right:
  - tvolume: { states: { loud: { when: "vol > 50" } } }
`)
	got, _ := bar.Right[0].Table.WhenStates(nil, module.P{"vol": 60})
	if !slices.Equal(got, []string{"loud"}) {
		t.Errorf("entry when should win, got %v", got)
	}
}

func TestWhenNotBool(t *testing.T) {
	bar := mustClean(t, "right:\n  - tvolume: { states: { x: { when: \"vol + 1\" } } }\n")
	if _, err := bar.Right[0].Table.WhenStates(nil, module.P{"vol": 1}); err == nil || !strings.Contains(err.Error(), "want true or false") {
		t.Errorf("want a bool error, got %v", err)
	}
}

func TestWhenIssues(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"right:\n  - tvolume: { states: { muted: { when: \"vol > 1\" } } }\n", `turns "muted" on itself`},
		{"right:\n  - tclock: { states: { fast: { when: \"true\", tick: 1s } } }\n", "can't set module options"},
		{"right:\n  - tvolume: { states: { x: { when: \"states.mute\" } } }\n", `did you mean "muted"`},
		{"right:\n  - tvolume: { states: { x: { when: \"maps.a['b'] == 1\" } } }\n", "not `maps`"},
		{"right:\n  - tvolume: { states: { x: { when: \"voll > 1\" } } }\n", `did you mean "vol"`},
		{"right:\n  - tvolume: { states: { x: { when: [a] } } }\n", "takes an expression"},
		{"right:\n  - tvolume: { states: { x: { when: \"vol >\" } } }\n", "x.when"},
		{"theme: { defaults: { states: { x: { when: \"true\" } } } }\nright: [tvolume]\n", "theme.modules.<name>"},
		{"right:\n  - tvolume: { states: { x: { when: \"true\" } }, on: { left: { set: x } } }\n", "can't set it"},
		{"right:\n  - tvolume: { states: { x: { when: \"true\" }, y: {} }, on: { left: { cycle: [y, x] } } }\n", "can't set it"},
	} {
		_, issues := compileString(t, c.src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), c.want) {
			t.Errorf("%q: want an issue with %q, got %v", c.src, c.want, issues.Err())
		}
	}
}

func TestMapsCascade(t *testing.T) {
	bar := mustClean(t, `
theme:
  defaults:
    maps:
      icons: { a: "A", b: "B" }
      gone: { x: 1 }
right:
  - tvolume:
      format: "{maps.icons[vol] ?? vol}"
      maps:
        icons: { b: "bee", c: 3 }
        gone: ~
      states:
        muted: { maps: { icons: { a: ~ } } }
`)
	tb := bar.Right[0].Table
	if !tb.UsesMaps() {
		t.Fatal("format reads maps")
	}
	got := tb.ResolveBlock(nil).Maps.Env()
	if got["icons"]["a"] != "A" || got["icons"]["b"] != "bee" || got["icons"]["c"] != uint64(3) {
		t.Errorf("merge: %v", got)
	}
	if _, ok := got["gone"]; ok {
		t.Errorf("`gone: ~` should drop the table: %v", got)
	}
	muted := tb.ResolveBlock([]string{"muted"}).Maps.Env()
	if muted["icons"]["a"] != nil || muted["icons"]["b"] != "bee" {
		t.Errorf("state layer: %v", muted)
	}
	plain := mustClean(t, "right: [tvolume]\n")
	if plain.Right[0].Table.UsesMaps() {
		t.Error("a format that never reads maps should not get them")
	}
}

func TestMapsIssues(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"right:\n  - tvolume: { format: \"{maps.icon[vol]}\", maps: { icons: {} } }\n", `did you mean "icons"`},
		{"right:\n  - tvolume: { maps: { icons: [a] } }\n", "must be a mapping of key: value"},
		{"right:\n  - tvolume: { maps: { icons: { a: [1] } } }\n", "must be text, a number or a bool"},
		{"right:\n  - tvolume: { maps: [a] }\n", "maps must be a mapping"},
	} {
		_, issues := compileString(t, c.src)
		if len(issues) == 0 || !strings.Contains(issues.Err().Error(), c.want) {
			t.Errorf("%q: want an issue with %q, got %v", c.src, c.want, issues.Err())
		}
	}
}
