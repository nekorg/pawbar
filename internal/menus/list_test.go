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
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/nekorg/pawbar/internal/draw/icon"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/menus/wire"
	"go.rockorager.dev/vaxis"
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

func TestListDimsStaysOnScreen(t *testing.T) {
	items := []wire.Item{{Label: strings.Repeat("x", 500)}}
	geo := wire.Geometry{MonW: 1440, PPCX: 16, Scale: 2, MarginX: 12}
	most := fitCells(geo)
	w, _ := listDimsPadded(items, wire.Pad{Left: 2, Right: 2}, most)
	if w != most {
		t.Errorf("width = %d, want %d", w, most)
	}
	if px := cellsToLogical(w, geo.PPCX, geo.Scale) + 2*geo.MarginX; px > geo.MonW {
		t.Errorf("%dpx on a %dpx monitor", px, geo.MonW)
	}
	if w, _ := listDimsPadded([]wire.Item{{Label: "short"}}, wire.Pad{}, most); w != 5+gutterCells+rightPadCells {
		t.Errorf("a short menu got %d wide", w)
	}
}

func TestListMost(t *testing.T) {
	geo := wire.Geometry{MonW: 1440, PPCX: 16, Scale: 2, MarginX: 12}
	fit := fitCells(geo)
	for _, c := range []struct {
		w    wire.MaxWidth
		want int
	}{
		{wire.MaxWidth{}, fit / 2},
		{wire.MaxWidth{Cells: 48}, 48},
		{wire.MaxWidth{Px: 600}, 75},
		{wire.MaxWidth{Percent: 25}, fit / 4},
		{wire.MaxWidth{Percent: 100}, fit},
		{wire.MaxWidth{Cells: 9999}, fit},
		{wire.MaxWidth{Cells: 1}, gutterCells + rightPadCells + 2},
	} {
		if got := listMost(geo, wire.MenuTheme{MaxWidth: c.w}); got != c.want {
			t.Errorf("%+v: %d cells, want %d", c.w, got, c.want)
		}
	}
	if got := listMost(wire.Geometry{}, wire.MenuTheme{}); got != 0 {
		t.Errorf("unknown monitor capped at %d", got)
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
		PPCX: 10.5, PPCY: 21.25, Scale: 2, MarginX: 2, MarginY: 3,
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
		r := newListRenderer(vaxis.NewOffscreenWindowPixels(5, 1, 12, 36), fg, wire.MenuTheme{})
		it := &wire.Item{ID: 1, IconPath: path, IconName: "system-run"}
		img := r.paint(it, r.key(it, fg))
		if got := img.At(iconSize/2, iconSize/2); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.file, got, tc.want)
		}
	}
}

func TestIconVariantsFollowMenuState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "open-symbolic.svg")
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16"/></svg>`), 0600); err != nil {
		t.Fatal(err)
	}
	it := &wire.Item{ID: 1, IconPath: path, IconData: []byte("bad png")}
	theme := wire.MenuTheme{}
	theme.Hover = wire.MenuStyle{HasFg: true, Fg: 0x00ff00}
	theme.Pressed = wire.MenuStyle{HasFg: true, Fg: 0xff0000}
	r := newListRenderer(vaxis.NewOffscreenWindowPixels(5, 1, 10, 24), color.White, theme)
	defer r.release()
	st := newListState()
	var prev *icon.Image
	for _, tc := range []struct {
		row     int
		pressed bool
		want    color.RGBA
	}{
		{-1, false, color.RGBA{255, 255, 255, 255}},
		{0, false, color.RGBA{0, 255, 0, 255}},
		{0, true, color.RGBA{255, 0, 0, 255}},
		{-1, false, color.RGBA{255, 255, 255, 255}},
	} {
		st.row, st.mousePressed = tc.row, tc.pressed
		fg := r.itemFg(it, 0, st)
		r.renderIcon(it, 0, 0, fg)
		key := r.key(it, fg)
		img := r.paint(it, key)
		if img.Bounds().Dx() != 20 || img.At(10, 10) != tc.want {
			t.Fatalf("state %+v: size %v color %v", tc, img.Bounds(), img.At(10, 10))
		}
		if prev != nil && r.sources[it.ID] != prev {
			t.Fatal("redecoded source on hover")
		}
		prev = r.sources[it.ID]
	}
	if len(r.icons) != 3 {
		t.Fatalf("got %d graphics, want one per distinct foreground", len(r.icons))
	}
}

func TestMenuIconWaitsForCellMetrics(t *testing.T) {
	for _, size := range [][2]int{{21, 0}, {0, 30}, {0, 0}} {
		win := vaxis.NewOffscreenWindowPixels(5, 1, size[0], size[1])
		r := newListRenderer(win, color.White, wire.MenuTheme{})
		r.renderIcon(&wire.Item{ID: 1, IconName: "test"}, 0, 0, color.White)
		if len(r.icons) != 0 || len(r.sources) != 0 {
			t.Fatal("loaded icon before panel had a usable cell size")
		}
	}
}
