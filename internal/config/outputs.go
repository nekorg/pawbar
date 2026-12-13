// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// OutputSel is `bar.outputs`: which monitors get a bar. Unset means every
// connected output; `all` and `none` are spelled out, and anything else is
// a name (or list of names) matched against the compositor's output names.
type OutputSel struct {
	All   bool
	Names []string
	set   bool
}

// Matches reports whether the output named name should get a bar.
func (s OutputSel) Matches(name string) bool {
	if s.All {
		return true
	}
	return slices.Contains(s.Names, name)
}

// Empty reports whether the selection can never match, i.e. `outputs: none`.
func (s OutputSel) Empty() bool { return !s.All && len(s.Names) == 0 }

func (s OutputSel) String() string {
	if s.All {
		return "all"
	}
	if len(s.Names) == 0 {
		return "none"
	}
	return "[" + strings.Join(s.Names, ", ") + "]"
}

func (s *OutputSel) UnmarshalYAML(n ast.Node) error {
	s.set = true
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		switch yamlx.Text(n) {
		case "all":
			s.All = true
		case "none", "":
			// no outputs
		default:
			s.Names = []string{yamlx.Text(n)}
		}
		return nil
	case yamlx.Seq:
		var names []string
		if err := yamlx.Decode(n, &names); err != nil {
			return err
		}
		if slices.Contains(names, "all") {
			s.All = true
			return nil
		}
		s.Names = names
		return nil
	default:
		return errors.New("outputs must be `all`, `none`, an output name or a list of names")
	}
}

func (s *OutputSel) fillDefaults() {
	if !s.set {
		s.All = true
	}
}

func (s OutputSel) validate(n ast.Node, issues *Issues) {
	seen := make(map[string]bool, len(s.Names))
	for _, name := range s.Names {
		switch {
		case name == "":
			issues.add("bar.outputs", n, "output name cannot be empty")
		case seen[name]:
			issues.add("bar.outputs", n, "output %q listed twice", name)
		}
		seen[name] = true
	}
}

// Override is one `outputs:` section: the same shape as the root document,
// applied over it for the bar running on that output.
type Override struct {
	Bar   ast.Node
	Theme Theme

	Left   []ModuleEntry
	Middle []ModuleEntry
	Right  []ModuleEntry
	// A side is only replaced when the section mentions it; mentioning it
	// with nothing under it empties that side on this output.
	hasLeft, hasMiddle, hasRight bool

	Key ast.Node // the output-name key, for issue positions
}

var outputKeys = []string{"bar", "theme", "left", "middle", "right"}

// parseOutputs parses the top-level `outputs:` mapping of output name to
// overrides.
func parseOutputs(n ast.Node, baseVars map[string]string, issues *Issues) map[string]*Override {
	if !yamlx.IsMap(n) {
		issues.add("outputs", n, "outputs must be a mapping of output name to overrides")
		return nil
	}
	out := make(map[string]*Override)
	for k, v := range yamlx.Pairs(n) {
		name := yamlx.Text(k)
		path := "outputs." + name
		if _, dup := out[name]; dup {
			issues.add(path, k, "output %q listed twice", name)
			continue
		}
		o := &Override{Key: k}
		out[name] = o

		if yamlx.IsNull(v) { // `outputs: {eDP-1:}` overrides nothing
			continue
		}
		if !yamlx.IsMap(v) {
			issues.add(path, v, "must be a mapping of bar/theme/left/middle/right")
			continue
		}
		// parse output theme first so @vars expand in output bar overrides
		for ok, ov := range yamlx.Pairs(v) {
			if yamlx.Text(ok) == "theme" && !yamlx.IsNull(ov) {
				parseTheme(ov, &o.Theme, issues)
			}
		}
		vars := baseVars
		if len(o.Theme.Vars) > 0 {
			vars = make(map[string]string, len(baseVars)+len(o.Theme.Vars))
			maps.Copy(vars, baseVars)
			maps.Copy(vars, o.Theme.Vars)
		}
		for ok, ov := range yamlx.Pairs(v) {
			opath := path + "." + yamlx.Text(ok)
			switch yamlx.Text(ok) {
			case "bar":
				if yamlx.IsNull(ov) {
					continue
				}
				expandVars(ov, vars)
				o.Bar = ov
				if sel := yamlx.Sub(ov, "outputs"); sel != nil {
					issues.add(opath+".outputs", sel,
						"bar.outputs selects which monitors get a bar; it has no effect inside an outputs: section")
				}
				// decode once so type errors and unknown keys show here
				bar := newBar()
				decodeInto(ov, opath, &bar, issues)
			case "theme":
				// already parsed above
			case "left", "middle", "right":
				entries := []ModuleEntry(nil)
				if !yamlx.IsNull(ov) {
					entries = parseEntries(ov, opath, issues)
				}
				switch yamlx.Text(ok) {
				case "left":
					o.Left, o.hasLeft = entries, true
				case "middle":
					o.Middle, o.hasMiddle = entries, true
				case "right":
					o.Right, o.hasRight = entries, true
				}
			default:
				issues.addHint(path, ok, didYouMean(yamlx.Text(ok), outputKeys),
					"unknown key %q", yamlx.Text(ok))
			}
		}
	}
	return out
}

// For returns the configuration for the bar running on output, with that
// output's `outputs:` section applied. Sides are replaced wholesale (lists
// cannot be merged predictably); bar and theme merge key by key.
func (f *File) For(output string) *File {
	if f == nil {
		return nil
	}
	o := f.Outputs[output]
	if o == nil {
		return f
	}

	c := *f
	c.Output = output

	if o.Bar != nil {
		bar := f.bar
		var discard Issues
		decodeInto(o.Bar, "", &bar, &discard)
		bar.fillDefaults()
		c.Bar = bar
	}
	if o.Theme.menus != nil {
		c.Theme.Menus = o.Theme.Menus
	}

	if len(o.Theme.Vars) > 0 {
		vars := make(map[string]string, len(f.Theme.Vars)+len(o.Theme.Vars))
		maps.Copy(vars, f.Theme.Vars)
		maps.Copy(vars, o.Theme.Vars)
		c.Theme.Vars = vars
	}
	if o.Theme.Defaults != nil {
		c.Theme.Defaults = mergeNodes(f.Theme.Defaults, o.Theme.Defaults)
	}
	if o.Theme.Modules != nil {
		c.Theme.Modules = mergeNodes(f.Theme.Modules, o.Theme.Modules)
	}

	if o.hasLeft {
		c.Left = o.Left
	}
	if o.hasMiddle {
		c.Middle = o.Middle
	}
	if o.hasRight {
		c.Right = o.Right
	}
	return &c
}

// Outputs returns the output names that have an `outputs:` section, sorted.
func (f *File) OutputNames() []string {
	names := make([]string, 0, len(f.Outputs))
	for name := range f.Outputs {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// mergeNodes returns a new mapping node with over's keys applied over
// base's: a key present in both replaces the base value, except when both
// sides are mappings, where the merge recurses (so `states:` merges per
// state rather than replacing the lot). Neither input is mutated.
func mergeNodes(base, over ast.Node) ast.Node {
	if over == nil {
		return base
	}
	if base == nil || !yamlx.IsMap(base) || !yamlx.IsMap(over) {
		return over
	}

	bm := yamlx.AsMap(base)
	merged := *bm
	merged.Values = slices.Clone(bm.Values)

	for ok, ov := range yamlx.Pairs(over) {
		replaced := false
		for i, mv := range merged.Values {
			if yamlx.KeyText(mv.Key) != yamlx.KeyText(ok) {
				continue
			}
			nv := *mv
			nv.Value = mergeNodes(mv.Value, ov)
			merged.Values[i] = &nv
			replaced = true
			break
		}
		if !replaced {
			merged.Values = append(merged.Values, ast.MappingValue(ok.GetToken(), ok.(ast.MapKeyNode), ov))
		}
	}
	return &merged
}
