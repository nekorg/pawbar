// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"errors"
	"testing"

	"github.com/nekorg/pawbar/internal/menus/menu"
)

type countingLink struct{ acquired int }

func (l *countingLink) Acquire() (*Conn, error) {
	l.acquired++
	return nil, errors.New("no panels here")
}
func (l *countingLink) Pointer(bool)    {}
func (l *countingLink) Menu(bool, bool) {}
func (l *countingLink) Dismiss()        {}

func TestDisabledMenusOpenNothing(t *testing.T) {
	l := &countingLink{}
	m := New(l, nil)
	m.Disable()
	h, err := m.openList(owner{id: 1}, menu.Anchor{}, &menu.List{Items: []menu.Item{{Label: "a"}}})
	if h != nil || err != nil {
		t.Fatalf("got %v, %v", h, err)
	}
	if l.acquired != 0 {
		t.Fatalf("asked for %d panels", l.acquired)
	}
}
