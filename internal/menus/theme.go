// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package menus

import (
	"reflect"

	"github.com/nekorg/pawbar/internal/menus/wire"
)

// SetTheme installs the menu visual theme sent on every subsequent MsgOpen,
// and to an open menu another program draws.
func (m *Menus) SetTheme(t wire.MenuTheme) {
	m.themeMu.Lock()
	old := m.theme
	m.theme = t
	m.themeMu.Unlock()
	if !reflect.DeepEqual(old, t) {
		m.themeTTY(old, t)
	}
}

func (m *Menus) currentTheme() wire.MenuTheme {
	m.themeMu.RLock()
	defer m.themeMu.RUnlock()
	return m.theme
}
