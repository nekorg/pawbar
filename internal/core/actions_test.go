// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

func TestSpawn(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(plain, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		c  module.Command
		ok bool
	}{
		{module.Command{"sh", "-c", "exit 3"}, true},
		{module.Command{"sh", "-c", "no-such-program-here"}, false},
		{module.Command{"sh", "-c", plain}, false},
		{module.Command{"no-such-program-here"}, false},
	} {
		if err := spawn(tc.c); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.c, err)
		}
	}
}
