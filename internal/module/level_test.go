// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"strings"
	"testing"
)

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]Level{
		"+5": {5, true}, "-5": {-5, true}, "50": {50, false}, "0": {0, false}, "+0.5": {0.5, true},
	} {
		if got, err := ParseLevel([]string{in}); err != nil || got != want {
			t.Errorf("%q = %+v, %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "5 5", "up", "5%", "150", "+101", "nan", "inf", "+-5"} {
		if got, err := ParseLevel(strings.Fields(in)); err == nil {
			t.Errorf("%q = %+v, want an error", in, got)
		}
	}
}
