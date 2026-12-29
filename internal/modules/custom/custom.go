// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package custom

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed custom.yaml
var defaults []byte

// Example config:
//
//	custom:
//	    format: "hello"
//	    fg: "@accent"
//	    states:
//	      alt: { format: "world" }
//	    on:
//	      left: { cycle: [alt] }
//	      right: { run: "pavucontrol" }
func init() {
	module.Define(func() *customModule { return &customModule{} }, module.Def{
		Name:     "custom",
		Doc:      "user-defined static text with states and actions",
		Defaults: defaults,
	})
}

type customModule struct{}

func (m *customModule) Init(*module.Ctx[module.None]) error  { return nil }
func (m *customModule) Render(w *module.Writer[module.None]) { w.Text(module.None{}) }
