// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

//go:build dev

package cmd

import (
	"io"
	"strings"
	"testing"
)

func TestDevRouting(t *testing.T) {
	for in, want := range map[string]string{
		"dev preview --full": "dev preview",
		"dev screenshot":     "dev screenshot",
	} {
		var c cli
		ctx, err := newParser(&c, io.Discard, io.Discard).Parse(strings.Fields(in))
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := ctx.Command(); got != want {
			t.Errorf("%q: command %q, want %q", in, got, want)
		}
	}
}
