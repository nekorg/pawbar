// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package locale

import (
	_ "embed"

	"github.com/nekorg/pawbar/internal/module"
)

//go:embed locale.yaml
var defaults []byte

type Options struct {
	Tick module.Duration `yaml:"tick"`
}

type data struct {
	Locale string `ph:"locale" doc:"language-REGION, e.g. en-US"`
}

func init() {
	module.Define(func() *localeModule { return &localeModule{} }, module.Def{
		Name:     "locale",
		Doc:      "current locale from the environment",
		Defaults: defaults,
	})
}
