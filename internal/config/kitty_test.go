// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import "testing"

func TestKittyConfigFile(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for in, want := range map[string]string{
		"":              "",
		"inherit":       "",
		"none":          "NONE",
		"/etc/k.conf":   "/etc/k.conf",
		"~/bar/k.conf":  "/home/me/bar/k.conf",
		"~other/k.conf": "~other/k.conf",
		"relative.conf": "relative.conf",
	} {
		if got := (KittySettings{Config: in}).ConfigFile(); got != want {
			t.Errorf("config %q: got %q, want %q", in, got, want)
		}
	}
}
