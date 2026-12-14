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

func TestKnownPlaceholdersPass(t *testing.T) {
	mustClean(t, `
right:
  - tvolume:
      format: "{maps.icons[string(vol)] ?? vol}"
      maps: { icons: { "0": "x" } }
  - topen: { format: "{whatever} {else}" }
`)
}
