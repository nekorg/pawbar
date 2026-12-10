// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"sync"

	"github.com/nekorg/pawbar/pkg/menus/wire"
)

var themeState struct {
	mu    sync.RWMutex
	theme wire.MenuTheme
}

// SetTheme installs the menu visual theme sent on every subsequent MsgOpen.
func SetTheme(t wire.MenuTheme) {
	themeState.mu.Lock()
	themeState.theme = t
	themeState.mu.Unlock()
}

func currentTheme() wire.MenuTheme {
	themeState.mu.RLock()
	t := themeState.theme
	themeState.mu.RUnlock()
	return t
}
