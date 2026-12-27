// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
)

func writeConf(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestKittyConfIncludes(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "kitty.conf")
	t.Setenv("PAWBAR_TEST_THEME", "dark")
	t.Setenv("KITTY_CONF_EXTRA", "cursor_shape beam\ninclude env.conf")
	writeConf(t, conf, `
# a comment
font_size 11
include themes/${PAWBAR_TEST_THEME}.conf
include os-${KITTY_OS}.conf
globinclude kitty.d/**/*.conf
envinclude KITTY_CONF_*
geninclude gen.py
include kitty.conf
`)
	writeConf(t, filepath.Join(dir, "themes/dark.conf"), "background_opacity 0.8\ninclude ../kitty.conf\n")
	writeConf(t, filepath.Join(dir, "os-linux.conf"), "tab_bar_edge top\n")
	writeConf(t, filepath.Join(dir, "kitty.d/a.conf"), "click_interval 0.3\n")
	writeConf(t, filepath.Join(dir, "kitty.d/deep/b.conf"), "click_interval 0.25\n")
	writeConf(t, filepath.Join(dir, "env.conf"), "scrollback_lines 10\n")
	writeConf(t, filepath.Join(dir, "gen.py"), "print('font_size 99')\n")

	c := readKittyConf(config.KittySettings{Config: conf})
	for key, want := range map[string]string{
		"font_size":          "11",
		"background_opacity": "0.8",
		"tab_bar_edge":       "top",
		"click_interval":     "0.25",
		"cursor_shape":       "beam",
		"scrollback_lines":   "10",
	} {
		if got := c.get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	want := []string{conf}
	for _, f := range []string{"themes/dark.conf", "os-linux.conf", "kitty.d/a.conf", "kitty.d/deep/b.conf", "env.conf"} {
		want = append(want, filepath.Join(dir, f))
	}
	slices.Sort(want[1:])
	got := slices.Clone(c.files)
	slices.Sort(got[1:])
	if !slices.Equal(got, want) {
		t.Errorf("files %v\nwant  %v", got, want)
	}
}

func TestKittyConfOpacity(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "kitty.conf")
	k := config.KittySettings{Config: conf}
	for _, c := range []struct {
		body string
		want float64
	}{
		{"", 1},
		{"background_opacity 0.7\n", 0.7},
		{"background_opacity 1.5\n", 1},
		{"background_opacity -2\n", 0},
		{"background_opacity 0.6\nbackground_opacity lots\n", 0.6},
	} {
		writeConf(t, conf, c.body)
		if got := readKittyConf(k).opacity(); got != c.want {
			t.Errorf("%q: opacity %v, want %v", c.body, got, c.want)
		}
	}
	writeConf(t, conf, "background_opacity 0.7\n")
	k.Overrides = []string{"background_opacity=0.4"}
	if got := readKittyConf(k).opacity(); got != 0.4 {
		t.Errorf("overrides win: %v", got)
	}
	k = config.KittySettings{Config: "NONE"}
	if c := readKittyConf(k); c.opacity() != 1 || len(c.files) != 0 {
		t.Errorf("config none read %v, opacity %v", c.files, c.opacity())
	}
}

func TestMenusInheritKittyOpacity(t *testing.T) {
	t.Cleanup(func() { setInheritedOpacity(1) })
	setInheritedOpacity(0.8)
	if th := compileMenuTheme(config.MenuTheme{}, nil); !th.HasOpacity || th.Opacity != 0.8 {
		t.Fatalf("unset theme.menus.opacity: %v %v", th.HasOpacity, th.Opacity)
	}
	half := 0.5
	if th := compileMenuTheme(config.MenuTheme{Opacity: &half}, nil); th.Opacity != 0.5 {
		t.Fatalf("theme.menus.opacity lost: %v", th.Opacity)
	}
	if a, _ := barBgAlpha(config.BarSettings{}); a != 0.8 {
		t.Fatalf("backdrop alpha %v", a)
	}
	if _, _, op := (config.BarSettings{}).ResolvedSurface(false, kittyOpacity()); op != 0.8 {
		t.Fatalf("bar opacity %v", op)
	}
}
