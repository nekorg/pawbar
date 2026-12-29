// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ws

import (
	"slices"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

func TestSplitName(t *testing.T) {
	for _, c := range []struct {
		in    string
		num   int
		label string
	}{
		{"1:web", 1, "web"}, {"3", 3, "3"}, {"web", -1, "web"}, {"10: mail", 10, "mail"}, {"2:", 2, "2:"},
	} {
		if n, l := splitName(c.in); n != c.num || l != c.label {
			t.Errorf("%q: %d %q, want %d %q", c.in, n, l, c.num, c.label)
		}
	}
}

func TestDescribe(t *testing.T) {
	d, st := describe(Workspace{ID: -98, Name: "special:magic", Special: true, Windows: 2, Monitor: "eDP-1"})
	if d.Name != "magic" || d.Num != -1 || d.Label != "magic" || d.Windows != 2 || d.Monitor != "eDP-1" {
		t.Errorf("data %+v", d)
	}
	if !st["special"] || !st["occupied"] || st["empty"] {
		t.Errorf("states %v", st)
	}
}

func decodeOpts(t *testing.T, src string) Options {
	t.Helper()
	var o Options
	if err := yamlx.Unmarshal([]byte(src), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

func names(list []Workspace) []string {
	out := make([]string, len(list))
	for i, w := range list {
		out[i] = w.Name
	}
	return out
}

func TestPersistent(t *testing.T) {
	live := []Workspace{
		{ID: 1, Name: "1", Monitor: "eDP-1", Windows: 1},
		{ID: 4, Name: "4", Monitor: "HDMI-A-1"},
	}
	o := decodeOpts(t, "persistent: [1, 2, 3, web]\n")
	m := &wsModule{b: &fakeBackend{list: live, placed: map[string]string{"3": "HDMI-A-1"}}, list: live, self: "eDP-1", opts: Options{Monitor: monitorSelf, Persistent: o.Persistent}}
	got := m.view()
	// 3 is pinned elsewhere by a rule, so this bar leaves it to that one
	if !slices.Equal(names(got), []string{"1", "2", "web"}) {
		t.Fatalf("view %v", names(got))
	}
	if !got[0].Persistent || got[0].Virtual || !got[1].Virtual || got[1].ID != 2 {
		t.Errorf("flags %+v", got)
	}
	if r := (&hyprBackend{}).Region(got[2]); r != "name:web" {
		t.Errorf("a named workspace that isn't there yet goes by name:, got %q", r)
	}

	o = decodeOpts(t, "persistent: { eDP-1: [1, 2], HDMI-A-1: [5] }\n")
	m.opts.Persistent = o.Persistent
	if got := names(m.view()); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("per output on eDP-1: %v", got)
	}
	m.opts.Monitor = monitorAll
	if got := names(m.view()); !slices.Equal(got, []string{"1", "2", "4", "5"}) {
		t.Errorf("monitor all: %v", got)
	}
}

func TestSort(t *testing.T) {
	list := func() []Workspace {
		return []Workspace{
			{ID: 3, Name: "3"}, {ID: -5, Name: "mail"}, {ID: 1, Name: "1:web"},
			{ID: 2, Name: "2", Virtual: true}, {ID: -9, Name: "chat"},
		}
	}
	for mode, want := range map[string][]string{
		sortCompositor: {"2", "3", "mail", "1:web", "chat"},
		sortNumber:     {"1:web", "2", "3", "chat", "mail"},
		sortName:       {"1:web", "2", "3", "chat", "mail"},
	} {
		l := list()
		sortWorkspaces(l, mode)
		if !slices.Equal(names(l), want) {
			t.Errorf("%s: %v, want %v", mode, names(l), want)
		}
	}
}

func TestShow(t *testing.T) {
	list := []Workspace{
		{ID: 1, Name: "1", Windows: 2},
		{ID: 2, Name: "2", Active: true, Visible: true},
		{ID: 3, Name: "3"},
		{ID: -98, Name: "special:magic", Special: true, Windows: 1},
	}
	o := decodeOpts(t, "show: \"(windows > 0 || states.active) && !states.special\"\n")
	m := &wsModule{b: &fakeBackend{list: list}, list: list, opts: Options{Monitor: monitorAll, Show: o.Show}}
	if got := names(m.view()); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("show: %v", got)
	}
	if out, _ := o.Show.MarshalYAML(); !strings.Contains(out.(string), "states.special") {
		t.Errorf("marshal %v", out)
	}
}

func TestOptionErrors(t *testing.T) {
	for src, want := range map[string]string{
		"show: \"states.activ\"\n": `no state "activ"`,
		"show: \"window > 0\"\n":   `no placeholder "window"`,
		"show: [a]\n":              "takes an expression",
		"persistent: 3\n":          "list of workspaces",
		"persistent: [[1]]\n":      "a name or a number",
		"persistent: { a: 1 }\n":   "persistent.a must be a list",
	} {
		var o Options
		err := yamlx.Unmarshal([]byte(src), &o)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
}

func TestStep(t *testing.T) {
	list := []Workspace{
		{ID: 1, Name: "1", Monitor: "eDP-1"},
		{ID: 2, Name: "2", Monitor: "eDP-1", Active: true, Visible: true},
		{ID: 3, Name: "3", Monitor: "eDP-1"},
	}
	fb := &fakeBackend{list: list}
	m := &wsModule{b: fb, list: list, self: "eDP-1", opts: Options{Monitor: monitorSelf}}
	wrap := module.VerbArgs{Args: []string{"wrap"}}
	_ = m.next(module.VerbArgs{})
	_ = m.prev(module.VerbArgs{})
	m.list[1].Active, m.list[2].Active = false, true
	_ = m.next(module.VerbArgs{})
	_ = m.next(wrap)
	// focus elsewhere: start from what this monitor shows
	m.list[2].Active = false
	m.list[0].Visible = true
	_ = m.prev(wrap)
	if want := []string{"3", "1", "1", "3"}; !slices.Equal(fb.went, want) {
		t.Errorf("went %v, want %v", fb.went, want)
	}
	if err := m.next(module.VerbArgs{Args: []string{"round"}}); err == nil {
		t.Error("an unknown argument should fail")
	}
}

func TestGotoHere(t *testing.T) {
	list := []Workspace{{ID: 4, Name: "4", Monitor: "HDMI-A-1"}}
	fb := &fakeBackend{list: list}
	m := &wsModule{b: fb, list: list, self: "eDP-1", opts: Options{Monitor: monitorAll}}
	m.shown = m.view()
	_ = m.gotoHere(module.VerbArgs{Region: "4"})
	m.self = ""
	_ = m.gotoHere(module.VerbArgs{Region: "4"})
	if want := []string{"4@eDP-1", "4"}; !slices.Equal(fb.went, want) {
		t.Errorf("went %v, want %v", fb.went, want)
	}
}
