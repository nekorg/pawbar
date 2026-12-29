// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"testing"

	"github.com/nekorg/pawbar/internal/yamlx"
)

func TestBoxUnmarshalYAML(t *testing.T) {
	c := func(v int) Length { return Length{Value: v} }
	px := func(v int) Length { return Length{Value: v, Px: true} }
	cases := []struct {
		name string
		src  string
		want Box
	}{
		{"scalar cells", "2", Box{c(2), c(2), c(2), c(2)}},
		{"scalar c suffix", `"2c"`, Box{c(2), c(2), c(2), c(2)}},
		{"scalar px", `"6px"`, Box{px(6), px(6), px(6), px(6)}},
		{"one", "[1]", Box{c(1), c(1), c(1), c(1)}},
		{"vertical horizontal", `[0, "8px"]`, Box{c(0), px(8), c(0), px(8)}},
		{"three", "[1, 2, 3]", Box{c(1), c(2), c(3), c(2)}},
		{"four", `[1, 2, "3px", 4]`, Box{c(1), c(2), px(3), c(4)}},
		{"map axes", `{x: "4px", y: 1}`, Box{c(1), px(4), c(1), px(4)}},
		{"map side beats axis", `{x: 2, right: 0, y: 1, top: 3}`, Box{c(3), c(0), c(1), c(2)}},
		{"map one side", "{left: 1}", Box{Left: c(1)}},
		{"negative", `[0, "-2px"]`, Box{c(0), px(-2), c(0), px(-2)}},
		{"null", "~", Box{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var b Box
			if err := yamlx.Unmarshal([]byte(tc.src), &b); err != nil {
				t.Fatalf("unmarshal %s: %v", tc.src, err)
			}
			if b != tc.want {
				t.Fatalf("got %+v, want %+v", b, tc.want)
			}
		})
	}
}

func TestBoxUnmarshalYAMLRejects(t *testing.T) {
	for _, src := range []string{"[1, 2, 3, 4, 5]", "[]", `"wide"`, `"6em"`, "{left: 1, inline: 2}", "[[1]]"} {
		var b Box
		if err := yamlx.Unmarshal([]byte(src), &b); err == nil {
			t.Errorf("%s: accepted as %+v", src, b)
		}
	}
}

func TestWriterAppliesCellAndPixelPadding(t *testing.T) {
	// cell padding emits rigid blank segments on both sides
	w := NewWriterCore(func([]string, string, P) Resolved {
		return Resolved{Padding: Box{Left: Length{Value: 1}, Right: Length{Value: 2}}}
	})
	w.Raw("hi")
	got := w.Segments()
	if len(got) != 3 {
		t.Fatalf("cell pad len = %d, want 3", len(got))
	}
	t0, _ := got[0].Content.(Text)
	t1, _ := got[1].Content.(Text)
	t2, _ := got[2].Content.(Text)
	if t0.S != " " || t0.Shrink != 0 || t1.S != "hi" || t2.S != "  " || t2.Shrink != 0 {
		t.Fatalf("unexpected cell padded segs: %+v", got)
	}

	// pixel padding annotates outer segments without changing text
	wPx := NewWriterCore(func([]string, string, P) Resolved {
		return Resolved{Padding: Box{
			Left:  Length{Value: 6, Px: true},
			Right: Length{Value: 10, Px: true},
		}}
	})
	wPx.Raw("hi")
	gotPx := wPx.Segments()
	if len(gotPx) != 1 || gotPx[0].PadLeftPx != 6 || gotPx[0].PadRightPx != 10 {
		t.Fatalf("unexpected px padded segs: %+v", gotPx)
	}
}

func TestWriterCarriesVerticalPadding(t *testing.T) {
	top, bottom := Length{Value: 4, Px: true}, Length{Value: 1}
	w := NewWriterCore(func([]string, string, P) Resolved {
		return Resolved{Padding: Box{Top: top, Left: Length{Value: 1}, Bottom: bottom}}
	})
	w.Raw("hi")
	got := w.Segments()
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	for i, s := range got {
		if s.PadTop != top || s.PadBottom != bottom {
			t.Fatalf("seg %d: top %v bottom %v, want %v %v", i, s.PadTop, s.PadBottom, top, bottom)
		}
	}
}

func TestWidth(t *testing.T) {
	for in, want := range map[string]Width{
		`48`:      {Length: Length{Value: 48}},
		`"48c"`:   {Length: Length{Value: 48}},
		`"600px"`: {Length: Length{Value: 600, Px: true}},
		`"50%"`:   {Percent: 50},
		`50%`:     {Percent: 50},
	} {
		var got Width
		if err := yamlx.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Errorf("%s: %+v, %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{`0`, `-3`, `"0%"`, `"101%"`, `"half"`, `[1]`, `"-6px"`} {
		var got Width
		if err := yamlx.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s passed as %+v", in, got)
		}
	}
}
