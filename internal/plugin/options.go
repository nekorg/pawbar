// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package plugin

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
	"go.rockorager.dev/vaxis"
)

// Option is one key a plugin adds to its config entry.
type Option struct {
	Name string
	Doc  string
	Type string
	// Values are what a choice can be.
	Values []string
	// Live options change while the plugin runs, the rest restart it.
	Live bool
}

var optionTypes = map[string]reflect.Type{
	"string":   reflect.TypeFor[string](),
	"int":      reflect.TypeFor[int](),
	"number":   reflect.TypeFor[float64](),
	"bool":     reflect.TypeFor[bool](),
	"duration": reflect.TypeFor[module.Duration](),
	"percent":  reflect.TypeFor[module.Percent](),
	"color":    reflect.TypeFor[module.Color](),
	"list":     reflect.TypeFor[[]string](),
	"choice":   reflect.TypeFor[string](),
}

const optionTypeNames = "string, int, number, bool, duration, percent, color, list or choice"

func (m *Manifest) parseOptions(n ast.Node) error {
	return each(n, "options", func(name string, n ast.Node) error {
		o := Option{Name: name}
		path := "options." + name
		if !nameRe.MatchString(name) {
			return bad(n, "option %q: use letters, digits and _", name)
		}
		if !yamlx.IsMap(n) {
			return bad(n, "%s needs a type, like %s: { type: string }", path, name)
		}
		err := spec(n, path, &o.Doc, func(key string, v ast.Node) (bool, error) {
			switch key {
			case "type":
				o.Type = yamlx.Text(v)
				if optionTypes[o.Type] == nil {
					return true, bad(v, "%s: type %q is not %s", path, o.Type, optionTypeNames)
				}
			case "values":
				return true, list(v, path+".values", &o.Values)
			case "live":
				return true, boolean(v, path+".live", &o.Live)
			default:
				return false, nil
			}
			return true, nil
		}, m.warnf)
		if err != nil {
			return err
		}
		switch {
		case o.Type == "":
			return bad(n, "%s needs a type: %s", path, optionTypeNames)
		case o.Type == "choice" && len(o.Values) == 0:
			return bad(n, "%s: a choice needs values: [a, b]", path)
		case o.Type != "choice" && len(o.Values) > 0:
			return bad(n, "%s: only a choice has values", path)
		}
		m.Options = append(m.Options, o)
		return nil
	})
}

// optionsFunc makes the struct config decodes the options into, just like
// the one a built-in module declares.
func (m *Manifest) optionsFunc() func() any {
	if len(m.Options) == 0 {
		return nil
	}
	fields := make([]reflect.StructField, len(m.Options))
	for i, o := range m.Options {
		fields[i] = reflect.StructField{
			Name: fmt.Sprintf("F%d", i),
			Type: optionTypes[o.Type],
			Tag:  reflect.StructTag(fmt.Sprintf(`yaml:"%s"`, o.Name)),
		}
	}
	t := reflect.StructOf(fields)
	return func() any { return reflect.New(t).Interface() }
}

func (m *Manifest) fixed() []string {
	var out []string
	for _, o := range m.Options {
		if !o.Live {
			out = append(out, o.Name)
		}
	}
	return out
}

func (m *Manifest) checkOptions(opts any) error {
	v := reflect.ValueOf(opts).Elem()
	for i, o := range m.Options {
		// empty is an option nobody set, reported as such
		if s := v.Field(i); o.Type == "choice" && s.String() != "" && !slices.Contains(o.Values, s.String()) {
			return fmt.Errorf("%s: %q is not one of %s", o.Name, s.String(), strings.Join(o.Values, ", "))
		}
	}
	return nil
}

// wireOptions turns decoded options into what the plugin gets: durations
// in seconds, colors as #rrggbb.
func (m *Manifest) wireOptions(opts any, rgb func(vaxis.Color) vaxis.Color) map[string]any {
	out := make(map[string]any, len(m.Options))
	if opts == nil {
		return out
	}
	v := reflect.ValueOf(opts).Elem()
	for i, o := range m.Options {
		f := v.Field(i).Interface()
		switch x := f.(type) {
		case module.Duration:
			f = x.Go().Seconds()
		case module.Percent:
			f = x.Go()
		case module.Color:
			c := x.Go()
			if c == module.PrevColor || c == module.NextColor {
				c = 0 // only the bar knows its neighbors
			}
			f, _ = module.Color(rgb(c)).MarshalYAML()
		case []string:
			if x == nil {
				f = []string{}
			}
		}
		out[o.Name] = f
	}
	return out
}
