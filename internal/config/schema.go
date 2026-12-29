// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// File is a parsed (but not yet compiled) pawbar.yaml.
type File struct {
	Bar BarSettings
	// bar is Bar before fillDefaults, what outputs: sections decode over
	bar    BarSettings
	Theme  Theme
	Left   []ModuleEntry
	Middle []ModuleEntry
	Right  []ModuleEntry
	// Outputs holds the per-output `outputs:` sections, applied over the
	// rest of the document by For.
	Outputs map[string]*Override

	// barNode is the raw bar section, for CheckEffects
	barNode ast.Node

	Path string
	// Output is the monitor this File was specialised for by For, empty
	// for the base document.
	Output string
}

// Theme holds user variables and bar-wide defaults.
type Theme struct {
	Vars map[string]string
	// Defaults is the raw `theme.defaults` mapping: Block keys plus an
	// optional `states:` mapping of Blocks. Kept as a node until compile.
	Defaults ast.Node
	// Modules is the raw `theme.modules` mapping of module name to the
	// same shape as Defaults, applied over it for that module only.
	Modules ast.Node
	Menus   MenuTheme
	// menus is the raw theme.menus, which an outputs: section decodes
	// over the base
	menus ast.Node
}

// ModuleEntry is one item in a left/middle/right list: a bare name or a
// single-key mapping of name to its options node.
type ModuleEntry struct {
	Name string
	Node ast.Node // nil when the entry is a bare name
	// At is the entry's name node, for positioning issues
	At   ast.Node
	Line int
	Col  int
}

var topLevelKeys = []string{"bar", "theme", "left", "middle", "right", "outputs"}

// Load parses config bytes into a File, collecting Issues instead of
// stopping at the first problem. The returned File is usable (with
// defaults) even when issues exist.
func Load(data []byte, path string) (*File, Issues) {
	var issues Issues
	f := &File{Path: path, bar: newBar()}
	f.Bar = f.bar
	f.Bar.fillDefaults()

	root, err := yamlx.Parse(data)
	if err != nil {
		issues.addErr("", "invalid yaml: ", err)
		return f, issues
	}
	if yamlx.IsNull(root) { // empty file
		return f, issues
	}
	if !yamlx.IsMap(root) {
		issues.add("", root, "top level must be a mapping")
		return f, issues
	}

	// parse theme first so @vars expand in bar and outputs before decoding
	for k, v := range yamlx.Pairs(root) {
		if yamlx.Text(k) == "theme" && !yamlx.IsNull(v) {
			parseTheme(v, &f.Theme, &issues)
		}
	}

	var barNode ast.Node
	for k, v := range yamlx.Pairs(root) {
		if yamlx.IsNull(v) { // `left:` with nothing under it is an empty section
			continue
		}
		switch yamlx.Text(k) {
		case "bar":
			barNode = v
			f.barNode = v
			expandVars(barNode, f.Theme.Vars)
			decodeInto(v, "bar", &f.bar, &issues)
		case "theme":
			// already parsed above
		case "left":
			f.Left = parseEntries(v, "left", &issues)
		case "middle":
			f.Middle = parseEntries(v, "middle", &issues)
		case "right":
			f.Right = parseEntries(v, "right", &issues)
		case "outputs":
			f.Outputs = parseOutputs(v, f.Theme.Vars, &issues)
		default:
			issues.addHint("", k, didYouMean(yamlx.Text(k), topLevelKeys),
				"unknown key %q", yamlx.Text(k))
		}
	}

	f.Bar = f.bar
	f.Bar.fillDefaults()
	f.Bar.validate(barNode, &issues)
	f.Theme.decodeMenus(MenuTheme{}, "theme.menus", f.Theme.Vars, &issues)

	// Substitute @vars everywhere they can appear. A per-output section
	// sees the base vars plus its own.
	expandFileVars(f, f.Theme.Vars)
	for _, name := range f.OutputNames() {
		o := f.Outputs[name]
		vars := f.Theme.Vars
		if len(o.Theme.Vars) > 0 {
			vars = make(map[string]string, len(f.Theme.Vars)+len(o.Theme.Vars))
			maps.Copy(vars, f.Theme.Vars)
			maps.Copy(vars, o.Theme.Vars)
		}
		if len(vars) > 0 {
			expandVars(o.Theme.Defaults, vars)
			expandVars(o.Theme.Modules, vars)
			for _, side := range [][]ModuleEntry{o.Left, o.Middle, o.Right} {
				for _, e := range side {
					expandVars(e.Node, vars)
				}
			}
		}
		if !f.Bar.Outputs.Matches(name) {
			issues.add("outputs."+name, o.Key,
				"not selected by bar.outputs (%s), so this section is never used", f.Bar.Outputs)
		}
		if o.Theme.menus != nil {
			o.Theme.decodeMenus(f.Theme.Menus, "outputs."+name+".theme.menus", vars, &issues)
		}
		// Settings only make sense merged: a base overflow.priority plus
		// an override's must still name all three anchors.
		if o.Bar != nil {
			merged := f.For(name)
			merged.Bar.validate(o.Bar, &issues)
		}
	}
	return f, issues
}

// expandFileVars substitutes @vars in the root document's theme defaults
// and module entries.
func expandFileVars(f *File, vars map[string]string) {
	if len(vars) == 0 {
		return
	}
	expandVars(f.Theme.Defaults, vars)
	expandVars(f.Theme.Modules, vars)
	for _, side := range [][]ModuleEntry{f.Left, f.Middle, f.Right} {
		for _, e := range side {
			expandVars(e.Node, vars)
		}
	}
}

// Read loads and parses the config file at path.
func Read(path string) (*File, Issues) {
	data, err := os.ReadFile(path)
	if err != nil {
		var issues Issues
		issues.add("", nil, "cannot read config: %v", err)
		f := &File{Path: path, bar: newBar()}
		f.Bar = f.bar
		f.Bar.fillDefaults()
		return f, issues
	}
	return Load(data, path)
}

func parseTheme(n ast.Node, t *Theme, issues *Issues) {
	if !yamlx.IsMap(n) {
		issues.add("theme", n, "theme must be a mapping")
		return
	}
	for k, v := range yamlx.Pairs(n) {
		if yamlx.IsNull(v) {
			continue
		}
		switch yamlx.Text(k) {
		case "vars":
			if err := yamlx.Decode(v, &t.Vars); err != nil {
				issues.add("theme.vars", v, "%s", yamlErr(err))
			}
			for _, name := range []string{"prev", "next"} {
				if _, ok := t.Vars[name]; ok {
					issues.add("theme.vars", v, "%q is taken: @%s is the color of the neighbor", name, name)
					delete(t.Vars, name)
				}
			}
		case "defaults":
			t.Defaults = v
		case "modules":
			if !yamlx.IsMap(v) {
				issues.add("theme.modules", v, "`modules` must be a mapping of module name to defaults")
				continue
			}
			t.Modules = v
		case "menus":
			t.menus = v
		default:
			issues.addHint("theme", k, didYouMean(yamlx.Text(k), []string{"vars", "defaults", "modules", "menus"}),
				"unknown key %q", yamlx.Text(k))
		}
	}
}

// decodeMenus decodes theme.menus over base once vars are known.
func (t *Theme) decodeMenus(base MenuTheme, path string, vars map[string]string, issues *Issues) {
	t.Menus = base
	if t.menus == nil {
		return
	}
	expandVars(t.menus, vars)
	decodeInto(t.menus, path, &t.Menus, issues)
	t.Menus.validate(t.menus, path, issues)
}

func parseEntries(n ast.Node, side string, issues *Issues) []ModuleEntry {
	if !yamlx.IsSeq(n) {
		issues.add(side, n, "%s must be a list of modules", side)
		return nil
	}
	items := yamlx.Items(n)
	out := make([]ModuleEntry, 0, len(items))
	for i, item := range items {
		path := fmt.Sprintf("%s[%d]", side, i)
		switch yamlx.KindOf(item) {
		case yamlx.Scalar, yamlx.Null:
			line, col := yamlx.Pos(item)
			out = append(out, ModuleEntry{Name: yamlx.Text(item), At: item, Line: line, Col: col})
		case yamlx.Map:
			if yamlx.Len(item) != 1 {
				issues.add(path, item,
					"a module entry must be a bare name or a single `name: {options}` mapping")
				continue
			}
			var key, val ast.Node
			for key, val = range yamlx.Pairs(item) {
			}
			line, col := yamlx.Pos(key)
			e := ModuleEntry{Name: yamlx.KeyText(key), At: key, Line: line, Col: col}
			switch {
			case yamlx.IsNull(val): // `- clock:` with nothing under it
			case yamlx.IsScalar(val) && e.Name != "join":
				e.Node = formatShorthand(val)
			default:
				e.Node = val
			}
			out = append(out, e)
		default:
			issues.add(path, item, "invalid module entry")
		}
	}
	return out
}

// formatShorthand expands a scalar entry value into a one-key options
// mapping: `- clock: "{time}"` means `- clock: {format: "{time}"}`. Format is
// the only key a scalar entry could plausibly mean. a `join` reads its own
// scalar: a gap or a separator.
func formatShorthand(v ast.Node) ast.Node {
	return yamlx.NewMap("format", v, v)
}

// expandVars replaces scalar values of the form "@name" with the value of
// theme.vars.name, recursively. Unmatched @refs are left for downstream
// parsing (built-in color names like @urgent live there).
func expandVars(n ast.Node, vars map[string]string) {
	if n == nil {
		return
	}
	if yamlx.IsScalar(n) && strings.HasPrefix(yamlx.Text(n), "@") {
		if v, ok := vars[strings.TrimPrefix(yamlx.Text(n), "@")]; ok {
			yamlx.SetString(n, v)
		}
		return
	}
	for _, v := range yamlx.Pairs(n) {
		expandVars(v, vars)
	}
	for _, c := range yamlx.Items(n) {
		expandVars(c, vars)
	}
}

// yamlErr is a decode error without the yaml library's own position, since
// issues carry theirs.
func yamlErr(err error) string {
	return yamlx.Message(err)
}
