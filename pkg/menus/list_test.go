// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/pawbar/pkg/menus/menu"
	"github.com/nekorg/pawbar/pkg/menus/wire"
)

func TestWireLevelAssignsUniqueResolvableIDs(t *testing.T) {
	c := newListCtrl(nil)
	level := []menu.Item{
		{Label: "one"},
		{Label: "two", Submenu: []menu.Item{{Label: "child"}}},
		{Separator: true},
	}
	wi := c.wireLevel(rootLevel, level)
	if len(wi) != 3 {
		t.Fatalf("wire items = %d, want 3", len(wi))
	}
	seen := map[int32]bool{}
	for i, w := range wi {
		if seen[w.ID] {
			t.Errorf("duplicate id %d", w.ID)
		}
		seen[w.ID] = true
		e, ok := c.lookup(w.ID)
		if !ok {
			t.Fatalf("id %d not in registry", w.ID)
		}
		if e.idx != i {
			t.Errorf("id %d resolves to index %d, want %d", w.ID, e.idx, i)
		}
	}
	if !wi[1].HasSubmenu {
		t.Error("item with static submenu should have HasSubmenu")
	}
	if !wi[2].Separator {
		t.Error("separator lost in projection")
	}
}

func TestApplyToggleRadioFlipsSiblings(t *testing.T) {
	c := newListCtrl(nil)
	level := []menu.Item{
		{Label: "a", Toggle: menu.ToggleRadio, Checked: true},
		{Label: "b", Toggle: menu.ToggleRadio},
		{Label: "plain"},
		{Label: "c", Toggle: menu.ToggleRadio},
	}
	wi := c.wireLevel(rootLevel, level)
	e, _ := c.lookup(wi[3].ID)
	c.applyToggle(e)
	want := []bool{false, false, false, true}
	for i, w := range want {
		if level[i].Checked != w {
			t.Errorf("item %d Checked = %v, want %v", i, level[i].Checked, w)
		}
	}
}

func TestApplyToggleCheckFlips(t *testing.T) {
	c := newListCtrl(nil)
	level := []menu.Item{{Label: "a", Toggle: menu.ToggleCheck}}
	wi := c.wireLevel(rootLevel, level)
	e, _ := c.lookup(wi[0].ID)
	c.applyToggle(e)
	if !level[0].Checked {
		t.Error("check item should be checked after toggle")
	}
	c.applyToggle(e)
	if level[0].Checked {
		t.Error("check item should be unchecked after second toggle")
	}
}

func TestListDims(t *testing.T) {
	items := []wire.Item{
		{Label: "short"},
		{Label: "the longest label"}, // 17 bytes
		{Separator: true},
	}
	w, h := listDims(items)
	if want := 17 + gutterCells + rightPadCells; w != want {
		t.Errorf("width = %d, want %d", w, want)
	}
	if h != 3 {
		t.Errorf("height = %d, want 3", h)
	}

	// Gutter content (icons, toggles, glyphs) renders inside the
	// fixed gutter and never widens the menu.
	items[0].IconName = "network-wireless"
	items[1].Toggle = wire.ToggleRadio
	items[0].Glyph = "x"
	if w2, _ := listDims(items); w2 != w {
		t.Errorf("width with gutter content = %d, want %d", w2, w)
	}

	// Never zero-sized.
	if _, h := listDims(nil); h != 1 {
		t.Errorf("empty list height = %d, want 1", h)
	}
}

func TestListDimsMeasuresCellsNotBytes(t *testing.T) {
	pad := gutterCells + rightPadCells
	cases := []struct {
		label string
		cells int
	}{
		{"plain ascii", 11},
		{"café", 4}, // 5 bytes, 4 cells
		{"日本語", 6},  // 9 bytes, 3 double-width graphemes
		{"a日b", 4},  // mixed
	}
	for _, c := range cases {
		w, _ := listDims([]wire.Item{{Label: c.label}})
		if want := c.cells + pad; w != want {
			t.Errorf("listDims(%q) width = %d, want %d", c.label, w, want)
		}
	}
}

func TestWireMsgRoundTrip(t *testing.T) {
	geo := wire.Geometry{
		MonW: 1000, MonH: 500, PanelX: 12, PanelY: 34,
		PPCX: 10.5, PPCY: 21.25, Scale: 2, Pad: 2,
		ParentX: 4, ParentY: 6, ParentW: 18, Row: 7,
	}
	in := wire.Msg{
		Type: wire.MsgUpdate,
		Items: []wire.Item{
			{ID: 7, Label: "hello", Toggle: wire.ToggleCheck, Checked: true, IconData: []byte{1, 2, 3}},
			{ID: 8, Separator: true},
		},
		Geo: &geo,
	}
	var buf bytes.Buffer
	if err := cbor.NewEncoder(&buf).Encode(in); err != nil {
		t.Fatalf("encode: %v", err)
	}
	var out wire.Msg
	if err := cbor.NewDecoder(&buf).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Type != in.Type || len(out.Items) != 2 || out.Geo == nil {
		t.Fatalf("round trip mangled message: %+v", out)
	}
	if !reflect.DeepEqual(out.Items, in.Items) {
		t.Errorf("items mangled: %+v", out.Items)
	}
	if *out.Geo != geo {
		t.Errorf("geometry mangled: %+v", *out.Geo)
	}
}

func TestWireLevelRetiresTheIDsItReplaces(t *testing.T) {
	c := newListCtrl(nil)
	level := []menu.Item{{Label: "a"}, {Label: "b"}}
	old := c.wireLevel(rootLevel, level)

	for range 20 {
		c.wireLevel(rootLevel, []menu.Item{{Label: "a"}, {Label: "b"}})
	}
	if len(c.reg) != 2 {
		t.Errorf("registry holds %d ids after 20 refreshes, want 2", len(c.reg))
	}
	for _, w := range old {
		if _, ok := c.lookup(w.ID); ok {
			t.Errorf("retired id %d still resolves", w.ID)
		}
	}
}

func TestSubmenuLevelsAreIndependent(t *testing.T) {
	c := newListCtrl(nil)
	root := c.wireLevel(rootLevel, []menu.Item{{Label: "parent", HasSubmenu: true}})
	sub := c.newLevel()
	c.wireLevel(sub, []menu.Item{{Label: "child"}})

	if _, _, ok := c.item(root[0].ID); !ok {
		t.Error("registering a submenu retired the root's ids")
	}
	// Refreshing the root must not disturb the open submenu's registrations.
	c.wireLevel(rootLevel, []menu.Item{{Label: "parent", HasSubmenu: true}})
	if st := c.levels[sub]; st == nil || len(st.ids) != 1 {
		t.Error("root refresh dropped the submenu level")
	}

	c.drop(sub)
	if _, ok := c.levels[sub]; ok {
		t.Error("dropped level still present")
	}
}

func TestResolvedSymbolicIconUsesMenuForeground(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><path fill="#444444" d="M0 0h16v16H0z"/></svg>`
	fg := color.RGBA{0xe6, 0xe4, 0xdf, 0xff}
	for _, tc := range []struct {
		file string
		want color.RGBA
	}{
		{"system-run-symbolic.svg", fg},
		{"system-run.svg", color.RGBA{0x44, 0x44, 0x44, 0xff}},
	} {
		path := filepath.Join(t.TempDir(), tc.file)
		if err := os.WriteFile(path, []byte(svg), 0600); err != nil {
			t.Fatal(err)
		}
		img, err := loadIcon(path, "system-run", fg)
		if err != nil {
			t.Fatal(err)
		}
		if got := img.At(24, 24); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.file, got, tc.want)
		}
	}
}
