// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"reflect"
	"strings"
	"sync"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// blockTags are the yaml keys of module.Block, the style surface shared by
// every module.
var blockTags = tagsOf(module.Block{})

// reservedEntryKeys are entry keys that are neither Block style nor module
// options.
var reservedEntryKeys = []string{"states", "on", "defaults", "priority", "id", "gap", "separator", "gap_hit"}

// tagsOf returns the yaml tags of v's struct fields.
func tagsOf(v any) []string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for _, f := range reflect.VisibleFields(t) {
		tag := f.Tag.Get("yaml")
		tag, _, _ = strings.Cut(tag, ",")
		if tag != "" && tag != "-" {
			out = append(out, tag)
		}
	}
	return out
}

var optionTagsCache sync.Map // options type -> []string

// optionTags returns the yaml keys of a module's options struct, cached
// per type.
func optionTags(def module.Def) []string {
	if def.Options == nil {
		return nil
	}
	opts := def.Options()
	t := reflect.TypeOf(opts)
	if tags, ok := optionTagsCache.Load(t); ok {
		return tags.([]string)
	}
	tags := tagsOf(opts)
	optionTagsCache.Store(t, tags)
	return tags
}

// checkKeys walks a mapping node and reports unknown keys against the
// allowed set, with did-you-mean hints.
func checkKeys(n ast.Node, path string, allowed []string, issues *Issues) {
	if n == nil || !yamlx.IsMap(n) {
		return
	}
	set := make(map[string]bool, len(allowed))
	for _, k := range allowed {
		set[k] = true
	}
	for k := range yamlx.Pairs(n) {
		if !set[yamlx.Text(k)] {
			hint := didYouMean(yamlx.Text(k), allowed)
			if isEntryOf(path, "tray") {
				switch yamlx.Text(k) {
				case "icon_size":
					hint = "remove icon_size, the theme uses the drawn size. set item.padding to change it"
				case "trim":
					hint = "use fit: drawing for true or fit: canvas for false"
				}
			}
			if yamlx.Text(k) == "id" && isEntryOf(path, "group") {
				hint = "remove it, only modules have an id"
			}
			if yamlx.Text(k) == "step" && (isEntryOf(path, "volume") || isEntryOf(path, "backlight")) {
				hint = "the bindings take the number now: `scroll-up: change +2` and `scroll-down: change -2` under `on`"
			}
			issues.addHint(path, k, hint,
				"unknown key %q", yamlx.Text(k))
		}
	}
}

// isEntryOf says path is an entry of the module, or a state of one.
func isEntryOf(path, name string) bool {
	return strings.HasSuffix(path, "."+name) || strings.Contains(path, "."+name+".states.")
}

// decodeBlock decodes the Block-tagged keys of a mapping into a Block.
// Non-Block keys in the node are ignored (they are options/states/on).
func decodeBlock(n ast.Node, path string, issues *Issues) module.Block {
	var b module.Block
	if n == nil {
		return b
	}
	if err := yamlx.Decode(n, &b); err != nil {
		issues.add(path, n, "%s", yamlErr(err))
	}
	if b.Padding != nil && b.Padding.Negative() {
		issues.add(path+".padding", subNodeOr(n, "padding", n), "cannot be negative")
	}
	// decoding skips null without calling UnmarshalYAML
	for k, v := range yamlx.Pairs(n) {
		if !yamlx.IsNull(v) {
			continue
		}
		switch key := yamlx.Text(k); key {
		case "effects":
			b.Effects = &module.Effects{Clear: true}
		case "tooltip":
			b.Tooltip = &module.TooltipSpec{Clear: true}
		case "maps":
			b.Maps = &module.Maps{Clear: true}
		default:
			b.Clear(key)
		}
	}
	return b
}

// subNodeOr returns the value node of key inside mapping n, falling back to
// alt when the key is absent, so an issue still gets a position.
func subNodeOr(n ast.Node, key string, alt ast.Node) ast.Node {
	if v := yamlx.Sub(n, key); v != nil {
		return v
	}
	return alt
}
