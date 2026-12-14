// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"strings"
	"testing"
)

func joined(segs []Segment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Str())
	}
	return b.String()
}

func TestItemGap(t *testing.T) {
	t.Parallel()
	w := NewWriterCore(func([]string, string, P) Resolved {
		return Resolved{Formatter: MustFormat("{x}")}
	})
	w.SetGap([]Segment{Txt("|")})
	w.Text(P{"x": "a"})
	w.Text(P{"x": ""}) // draws nothing, so no gap either side of it
	w.Raw("b")
	w.Text(P{"x": "c"})
	if got := joined(w.Segments()); got != "a|b|c" {
		t.Errorf("got %q", got)
	}

	// no gap with one item, or none set
	one := NewWriterCore(func([]string, string, P) Resolved { return Resolved{} })
	one.SetGap([]Segment{Txt("|")})
	one.Raw("a")
	if got := joined(one.Segments()); got != "a" {
		t.Errorf("one item: %q", got)
	}
}

func TestItemGapEveryLevel(t *testing.T) {
	t.Parallel()
	f, err := CompileFormatList([]string{"{x} wide", "{x}"})
	if err != nil {
		t.Fatal(err)
	}
	w := NewWriterCore(func([]string, string, P) Resolved { return Resolved{Formatter: f} })
	w.SetGap([]Segment{Txt("|")})
	w.Text(P{"x": "a"})
	w.Text(P{"x": "b"})
	lv := w.Levels()
	if len(lv) != 2 || joined(lv[0]) != "a wide|b wide" || joined(lv[1]) != "a|b" {
		t.Errorf("levels %q %q", joined(lv[0]), joined(lv[1]))
	}
}
