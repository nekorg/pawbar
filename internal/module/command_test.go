// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/nekorg/pawbar/internal/yamlx"
)

func TestCommandForms(t *testing.T) {
	for src, want := range map[string][]string{
		`"uptime -p | sed 's/up //'"`: {"sh", "-c", "uptime -p | sed 's/up //'"},
		`[cat, /proc/loadavg]`:        {"cat", "/proc/loadavg"},
	} {
		n, err := yamlx.Parse([]byte("command: " + src))
		if err != nil {
			t.Fatal(err)
		}
		var c Command
		if err := yamlx.Decode(yamlx.Sub(n, "command"), &c); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if !slices.Equal(c, want) {
			t.Errorf("%s: got %q", src, c)
		}
		if out, err := yaml.MarshalWithOptions(c, yaml.Flow(true)); err != nil || strings.TrimSpace(string(out)) != src {
			t.Errorf("%s: written as %q, %v", src, out, err)
		}
	}
	for _, src := range []string{`""`, `"  "`, `[]`, `{a: b}`} {
		n, _ := yamlx.Parse([]byte("command: " + src))
		var c Command
		if yamlx.Decode(yamlx.Sub(n, "command"), &c) == nil {
			t.Errorf("%s: accepted", src)
		}
	}
}

func TestCommandProgram(t *testing.T) {
	sh := func(s string) Command { return Command{"sh", "-c", s} }
	for _, tc := range []struct {
		c    Command
		want string
	}{
		{sh(`./run "$HOME" | cat`), "./run"},
		{sh("exec python3 main.py"), "python3"},
		{sh("DEBUG=1 ./run"), ""},
		{sh("cd src && ./run"), ""},
		{sh("~/run"), ""},
		{sh("$EDITOR x"), ""},
		{Command{"a b", "c"}, "a b"},
	} {
		if got := tc.c.Program(); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.c, got, tc.want)
		}
	}
}
