// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package bar

import (
	"testing"

	"github.com/nekorg/pawbar/internal/config"
)

func TestMenusInheritKittyOpacity(t *testing.T) {
	t.Cleanup(func() { SetKittyOpacity(1) })
	SetKittyOpacity(0.8)
	if th := compileMenuTheme(config.MenuTheme{}, nil); !th.HasOpacity || th.Opacity != 0.8 {
		t.Fatalf("unset theme.menus.opacity: %v %v", th.HasOpacity, th.Opacity)
	}
	half := 0.5
	if th := compileMenuTheme(config.MenuTheme{Opacity: &half}, nil); th.Opacity != 0.5 {
		t.Fatalf("theme.menus.opacity lost: %v", th.Opacity)
	}
	if a, _ := barBgAlpha(config.BarSettings{}); a != 0.8 {
		t.Fatalf("backdrop alpha %v", a)
	}
	if _, _, op := (config.BarSettings{}).ResolvedSurface(false, kittyOpacity()); op != 0.8 {
		t.Fatalf("bar opacity %v", op)
	}
}
