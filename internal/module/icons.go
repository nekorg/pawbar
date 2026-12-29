// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"regexp"
)

var iconNames = map[string]string{
	"disk":    "",
	"compass": "",
}

var iconRE = regexp.MustCompile(`@[@A-Za-z0-9_]+`)

func resolveIcon(s string) string {
	return iconRE.ReplaceAllStringFunc(s, func(m string) string {
		if m == "@@" {
			return "@"
		}
		if g, ok := iconNames[m[1:]]; ok {
			return g
		}
		return m
	})
}
