// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"sync"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

var defaultsCache sync.Map // defaults yaml -> ast.Node (nil when none shipped)

// defaultsNode returns the parsed mapping of a module's shipped defaults
// yaml, or nil when the module ships none. The node is parsed once and
// shared read-only afterwards; it never goes through expandVars
// because shipped files may only reference built-in `@` color names, not
// user theme vars. module.Register already rejected syntactically invalid
// defaults, so parse failures here cannot happen for registered modules.
func defaultsNode(def module.Def) ast.Node {
	if v, ok := defaultsCache.Load(string(def.Defaults)); ok {
		n, _ := v.(ast.Node)
		return n
	}
	var node ast.Node
	if len(def.Defaults) > 0 {
		if doc, err := yamlx.Parse(def.Defaults); err == nil && yamlx.IsMap(doc) {
			node = doc
		}
	}
	defaultsCache.Store(string(def.Defaults), node)
	return node
}
