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

func TestPaddingUnmarshalYAML(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want Padding
	}{
		{"scalar cells", "2", Padding{Left: PadSide{Value: 2}, Right: PadSide{Value: 2}}},
		{"scalar px", `"6px"`, Padding{Left: PadSide{Value: 6, Px: true}, Right: PadSide{Value: 6, Px: true}}},
		{"pair mixed", `[1, "8px"]`, Padding{Left: PadSide{Value: 1}, Right: PadSide{Value: 8, Px: true}}},
		{"map x", `{x: "4px"}`, Padding{Left: PadSide{Value: 4, Px: true}, Right: PadSide{Value: 4, Px: true}}},
		{"map sides", `{left: 1, right: "10px"}`, Padding{Left: PadSide{Value: 1}, Right: PadSide{Value: 10, Px: true}}},
		{"map x overridden", `{x: 2, right: 0}`, Padding{Left: PadSide{Value: 2}, Right: PadSide{Value: 0}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var p Padding
			if err := yamlx.Unmarshal([]byte(tc.src), &p); err != nil {
				t.Fatalf("unmarshal %s: %v", tc.src, err)
			}
			if p != tc.want {
				t.Fatalf("got %+v, want %+v", p, tc.want)
			}
		})
	}
}

func TestWriterAppliesCellAndPixelPadding(t *testing.T) {
	// cell padding emits rigid blank segments on both sides
	w := NewWriterCore(func([]string, string, P) Resolved {
		return Resolved{Padding: Padding{Left: PadSide{Value: 1}, Right: PadSide{Value: 2}}}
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
		return Resolved{Padding: Padding{
			Left:  PadSide{Value: 6, Px: true},
			Right: PadSide{Value: 10, Px: true},
		}}
	})
	wPx.Raw("hi")
	gotPx := wPx.Segments()
	if len(gotPx) != 1 || gotPx[0].PadLeftPx != 6 || gotPx[0].PadRightPx != 10 {
		t.Fatalf("unexpected px padded segs: %+v", gotPx)
	}
}
