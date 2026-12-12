// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import "github.com/nekorg/pawbar/pkg/menus/wire"

// SetTheme installs the menu visual theme sent on every subsequent MsgOpen.
func (m *Menus) SetTheme(t wire.MenuTheme) {
	m.themeMu.Lock()
	m.theme = t
	m.themeMu.Unlock()
}

func (m *Menus) currentTheme() wire.MenuTheme {
	m.themeMu.RLock()
	defer m.themeMu.RUnlock()
	return m.theme
}
