// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package window

import (
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/services/hypr"
)

func TestClientWindow(t *testing.T) {
	c := hypr.Client{
		Address: "0xa", Title: "t", Class: "c", InitialTitle: "it", InitialClass: "ic",
		Pid: 7, Xwayland: true, Floating: true, Pinned: true, Fullscreen: 2,
		Grouped: []any{"0xa", "0xb"},
	}
	c.Workspace.Name = "web"
	w := clientWindow(c)
	want := Window{
		Title: "t", Class: "c", InitialTitle: "it", InitialClass: "ic", Workspace: "web",
		Pid: 7, Xwayland: true, Floating: true, Fullscreen: true, Pinned: true, Grouped: true,
	}
	if w != want {
		t.Errorf("got %+v\nwant %+v", w, want)
	}
	// maximized is not fullscreen, and an empty group is no group
	c.Fullscreen, c.Grouped = 1, []any{}
	if w := clientWindow(c); w.Fullscreen || w.Grouped {
		t.Errorf("maximized or ungrouped read as %+v", w)
	}
}

func TestWindowOnPicksLastFocused(t *testing.T) {
	ws := []hypr.Workspace{{Id: 1, Lastwindow: "0xb"}}
	clients := []hypr.Client{{Address: "0xa", Title: "a"}, {Address: "0xb", Title: "b", Class: "k"}}
	clients[0].Workspace.Id, clients[1].Workspace.Id = 1, 1
	if w, addr := windowOn(1, ws, clients); w.Title != "b" || addr != "0xb" {
		t.Errorf("got %+v %s", w, addr)
	}
	if w, _ := windowOn(2, ws, clients); w != (Window{}) {
		t.Errorf("empty workspace gave %+v", w)
	}
}

type statesFormatter struct{ states []string }

func (s statesFormatter) Render(module.P) (string, error) { return strings.Join(s.states, "+"), nil }
func (s statesFormatter) Levels() int                     { return 1 }
func (s statesFormatter) RenderParts(int, module.P) ([]module.Part, error) {
	text, _ := s.Render(nil)
	return []module.Part{{Text: text}}, nil
}

func render(m *windowModule) string {
	w := module.NewWriterCore(func(extra []string, _ string, _ module.P) module.Resolved {
		return module.Resolved{Formatter: statesFormatter{states: extra}}
	})
	m.Render(&module.Writer[data]{WriterCore: w})
	var out []string
	for _, seg := range w.Segments() {
		out = append(out, seg.Str())
	}
	return strings.Join(out, "|")
}

func TestRenderStates(t *testing.T) {
	m := &windowModule{}
	if got := render(m); got != "empty" {
		t.Errorf("no window: %q", got)
	}
	m.win = Window{Title: "t", Floating: true, Pinned: true}
	if got := render(m); got != "floating+pinned" {
		t.Errorf("one segment with its states, got %q", got)
	}
}
