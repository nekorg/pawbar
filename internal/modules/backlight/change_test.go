// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd
package backlight

import (
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

type fakeBackend struct{ pct int }

func (f *fakeBackend) Name() string                     { return "fake" }
func (f *fakeBackend) Start(*module.Ctx[Options]) error { return nil }
func (f *fakeBackend) Pct() int                         { return f.pct }
func (f *fakeBackend) Raw() (int, int)                  { return f.pct, 0 }
func (f *fakeBackend) Set(pct int) error                { f.pct = pct; return nil }
func (f *fakeBackend) Stop()                            {}

func TestChange(t *testing.T) {
	b := &fakeBackend{pct: 50}
	m := &backlightModule{b: b}
	for _, s := range []struct {
		arg   string
		steps float64
		want  int
	}{
		{"+5", 0, 55}, {"-10", 0, 45}, {"+5", 0.1, 45}, {"+5", 0.1, 46}, // half a percent at a time
		{"30", 0.1, 30}, {"+80", 0, 100}, {"-100", 0, 0}, {"0.4", 0, 0},
	} {
		if err := m.change(module.VerbArgs{Args: []string{s.arg}, Steps: s.steps}); err != nil || b.pct != s.want {
			t.Fatalf("change %s: %d%%, %v, want %d%%", s.arg, b.pct, err, s.want)
		}
	}
}
