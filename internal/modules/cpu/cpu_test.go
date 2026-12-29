// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package cpu

import (
	"testing"
	"time"
)

func TestHold(t *testing.T) {
	var h hold
	start := time.Now()
	for i, s := range []struct {
		on   bool
		at   time.Duration
		want bool
	}{
		{true, 0, false}, {true, 6 * time.Second, false}, {true, 7 * time.Second, true},
		{false, 8 * time.Second, false}, {true, 9 * time.Second, false}, {true, 16 * time.Second, true},
	} {
		if got := h.set(s.on, start.Add(s.at), 7*time.Second); got != s.want {
			t.Errorf("step %d: %v, want %v", i, got, s.want)
		}
	}
	h = hold{}
	if !h.set(true, start, 0) {
		t.Error("without a time it has to be on at once")
	}
}
