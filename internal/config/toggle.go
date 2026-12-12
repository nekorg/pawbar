// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// Toggle is a feature that is either off or on with settings:
//
//	key: false          off
//	key: true           on, settings from the layer below kept
//	key: {a: 1}         on with these settings (enabled: false keeps it off)
//	key: "value"        on with the main setting, for types with a shorthand
type Toggle[T any] struct {
	On  bool
	Val T
}

// shorthand is implemented by Toggle settings that have a main field a
// bare string sets.
type shorthand interface {
	setShorthand(s string) error
}

const offHint = "use false to turn it off"

func (t *Toggle[T]) decodeNode(n ast.Node, path string, issues *Issues) {
	switch {
	case yamlx.IsNull(n):
		issues.addHint(path, n, offHint, "needs a value")
	case yamlx.IsBool(n):
		t.On, _ = yamlx.Bool(n)
	case yamlx.IsMap(n):
		on := true
		if ev := yamlx.Sub(n, "enabled"); ev != nil {
			if !yamlx.IsBool(ev) {
				issues.add(path+".enabled", ev, "must be true or false")
			} else {
				on, _ = yamlx.Bool(ev)
			}
		}
		decodeStruct(n, path, reflectElem(&t.Val), issues, "enabled")
		t.On = on
	case yamlx.IsString(n) && yamlx.Text(n) == "none":
		issues.addHint(path, n, offHint, `"none" is not a value here`)
	case yamlx.IsString(n):
		s, ok := any(&t.Val).(shorthand)
		if !ok {
			issues.add(path, n, "must be true, false or a mapping")
			return
		}
		if err := s.setShorthand(yamlx.Text(n)); err != nil {
			issues.add(path, n, "%v", err)
			return
		}
		t.On = true
	default:
		issues.add(path, n, "must be true, false or a mapping")
	}
}

// UnmarshalYAML lets a Toggle sit inside structs decoded by the yaml
// library directly; the first issue becomes the error.
func (t *Toggle[T]) UnmarshalYAML(n ast.Node) error {
	var issues Issues
	t.decodeNode(n, "", &issues)
	if len(issues) > 0 {
		i := issues[0]
		i.Line, i.Col = 0, 0
		return errors.New(i.Error())
	}
	return nil
}
