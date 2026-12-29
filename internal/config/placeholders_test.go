// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"strings"
	"testing"
)

func TestUnknownPlaceholderFailsLoad(t *testing.T) {
	cases := map[string]string{
		"format":       `right: [{tvolume: {format: "{voll}%"}}]`,
		"expression":   `right: [{tvolume: {format: "{voll > 0 ? 'on' : 'off'}"}}]`,
		"state format": `right: [{tvolume: {states: {muted: {format: "{voll}"}}}}]`,
		"tooltip":      `right: [{tvolume: {tooltip: {format: "{voll}"}}}]`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, issues := compileString(t, src)
			err := issues.Err()
			if err == nil || !strings.Contains(err.Error(), `no placeholder "voll"`) {
				t.Fatalf("want unknown placeholder, got %v", err)
			}
			if !strings.Contains(err.Error(), `"vol"`) {
				t.Errorf("want a hint at vol, got %v", err)
			}
		})
	}
}

func TestNumberFormatOnText(t *testing.T) {
	for name, src := range map[string]string{
		"brace": `right: [{ttext: {format: "{title:.1f}"}}]`,
		"fmt":   `right: [{ttext: {format: "{fmt(title, '.1f')}"}}]`,
		"bool":  `right: [{ttext: {format: "{on:d}"}}]`,
	} {
		t.Run(name, func(t *testing.T) {
			_, issues := compileString(t, src)
			if err := issues.Err(); err == nil || !strings.Contains(err.Error(), "isn't a number") {
				t.Errorf("got %v", err)
			}
		})
	}
	mustClean(t, `
right:
  - ttext: { format: "{title:.8} {title:-20s} {title:q} {on} {n:.1f} {n:03}" }
  - topen: { format: "{whatever:.1f}" }
`)
}

func TestGroupTooltipHasNoPlaceholders(t *testing.T) {
	_, issues := compileString(t, `right: [{group: {tooltip: "{vol}%", modules: [tvolume]}}]`)
	if err := issues.Err(); err == nil || !strings.Contains(err.Error(), "a group has no placeholders") {
		t.Errorf("got %v", err)
	}
	mustClean(t, `right: [{group: {tooltip: "[bold]sound[/] {upper('x')}", modules: [tvolume]}}]`)
}

func TestGroupHasNoID(t *testing.T) {
	_, issues := compileString(t, `right: [{group: {id: a, modules: [tvolume]}}]`)
	if err := issues.Err(); err == nil || !strings.Contains(err.Error(), "only modules have an id") {
		t.Errorf("got %v", err)
	}
}

func TestKnownPlaceholdersPass(t *testing.T) {
	mustClean(t, `
right:
  - tvolume:
      format: "{maps.icons[string(vol)] ?? vol}"
      maps: { icons: { "0": "x" } }
  - topen: { format: "{whatever} {else}" }
`)
}

func TestUnknownTagColorFailsLoad(t *testing.T) {
	const vars = "theme: {vars: {accent: red}}\n"
	cases := map[string]string{
		"format":        `right: [{tvolume: {format: "[@acent]{vol}[/]"}}]`,
		"background":    `right: [{tvolume: {format: "[bold on @acent]{vol}[/]"}}]`,
		"list":          `right: [{tvolume: {format: ["{vol}%", "[@acent]{vol}"]}}]`,
		"state":         `right: [{tvolume: {states: {muted: {format: "[@acent]x"}}}}]`,
		"tooltip":       `right: [{tvolume: {tooltip: "[@acent]{vol}"}}]`,
		"group tooltip": `right: [{group: {tooltip: "[@acent]x", modules: [tvolume]}}]`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, issues := compileString(t, vars+src+"\n")
			err := issues.Err()
			if err == nil || !strings.Contains(err.Error(), `unrecognised color "@acent"`) {
				t.Fatalf("want an unknown color, got %v", err)
			}
			if len(issues) != 1 || !strings.Contains(err.Error(), `"accent"`) {
				t.Errorf("want one issue with a hint at accent, got %v", err)
			}
		})
	}
	mustClean(t, vars+`right: [{tvolume: {format: "[@accent on @urgent]a[/][@prev on @next]b[/][default]c"}}]`+"\n")
}

func TestTagColorFromAnOutput(t *testing.T) {
	mustClean(t, `
right: [{tvolume: {format: "[@accent]{vol}"}}]
theme: {vars: {accent: red}}
outputs: {DP-1: {theme: {vars: {accent: blue}}}}
`)
}
