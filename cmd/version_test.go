// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestBuildStampString(t *testing.T) {
	for _, c := range []struct {
		s    buildStamp
		want string
	}{
		{buildStamp{version: "v0.1.0"}, "pawbar v0.1.0"},
		{buildStamp{version: "v0.1.0", commit: "5e203d1", date: "2026-12-15"}, "pawbar v0.1.0 (5e203d1, 2026-12-15)"},
		{buildStamp{version: "v0.1.0", commit: "5e203d1", dirty: true}, "pawbar v0.1.0 (5e203d1+dirty)"},
	} {
		if got := c.s.String(); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.s, got, c.want)
		}
	}
}

func TestVersionFlag(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v9.9.9"
	var out, errb bytes.Buffer
	if code := run([]string{"--version"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "pawbar v9.9.9") {
		t.Fatalf("got %q", out.String())
	}
}
