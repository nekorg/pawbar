// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package sessioncontrols

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/menus/session"
	"github.com/nekorg/pawbar/pkg/module"
)

//go:embed sessioncontrols.yaml
var defaults []byte

func init() {
	module.Define(func() *scModule { return &scModule{} }, module.Def{
		Name:     "sessioncontrols",
		Doc:      "session menu launcher (lock, logout, shutdown, ...)",
		Defaults: defaults,
	}, module.Verb("menu", "open the session menu at the pointer", (*scModule).menu, module.Menu))
}

type scModule struct {
	ctx *module.Ctx[module.None]
}

func (m *scModule) Init(ctx *module.Ctx[module.None]) error {
	m.ctx = ctx
	return nil
}

func (m *scModule) menu(a module.VerbArgs) error {
	return m.ctx.Menus().OpenList(a.Anchor(), session.Menu())
}

func (m *scModule) Render(w *module.Writer[module.None]) {
	w.Text(module.None{})
}
