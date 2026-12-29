// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"slices"
	"testing"
)

func TestWriterHandsMapsToFormat(t *testing.T) {
	f := MustFormat("{maps.icons[name] ?? name}|{maps.nope[name] ?? '-'}")
	tables := map[string]map[string]any{"icons": {"web": "W"}}
	var seen P
	w := NewWriterCore(func(_ []string, _ string, data P) Resolved {
		seen = data
		return Resolved{Formatter: f, Maps: tables}
	})
	data := P{"name": "web"}
	w.Text(data)
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	if got := segText(w.Segments()); got != "W|-" {
		t.Errorf("got %q", got)
	}
	if _, ok := data["maps"]; ok {
		t.Error("the module's data map was written to")
	}
	if seen["name"] != "web" {
		t.Errorf("resolver did not get the data: %v", seen)
	}
}

func segText(segs []Segment) string {
	var s string
	for _, seg := range segs {
		if tc, ok := seg.Content.(Text); ok {
			s += tc.S
		}
	}
	return s
}

func TestCondition(t *testing.T) {
	c, err := CompileCondition("states.muted && vol < 10")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Refs("states"), []string{"muted"}) {
		t.Errorf("refs %v", c.Refs("states"))
	}
	env := map[string]any{"vol": 5, "states": map[string]bool{"muted": true}}
	if ok, err := c.Eval(env); !ok || err != nil {
		t.Errorf("want true, got %v %v", ok, err)
	}
	if ok, err := c.Eval(map[string]any{"states": map[string]bool{}}); ok || err != nil {
		t.Errorf("a missing placeholder should be false, got %v %v", ok, err)
	}
}

func TestFormatRefs(t *testing.T) {
	f, err := CompileFormatList([]string{"{maps.a[x]}", "{maps['b'][x] ?? maps.a[x]}"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Refs("maps"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("refs %v", got)
	}
}
