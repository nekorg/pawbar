// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"reflect"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// nodeDecoder is implemented by types that decode themselves while still
// reporting positioned issues, like Toggle.
type nodeDecoder interface {
	decodeNode(n ast.Node, path string, issues *Issues)
}

var (
	nodeDecoderType = reflect.TypeFor[nodeDecoder]()
	nodeUnmarshaler = reflect.TypeFor[yaml.NodeUnmarshaler]()
)

// decodeInto decodes n over dst (a pointer to a struct), one key at a
// time, so a bad value is an issue at that value and the rest still
// decode. Absent keys keep what dst already holds, which is how defaults
// and per-output overrides layer.
func decodeInto(n ast.Node, path string, dst any, issues *Issues, extra ...string) {
	decodeStruct(n, path, reflect.ValueOf(dst).Elem(), issues, extra...)
}

func decodeStruct(n ast.Node, path string, dst reflect.Value, issues *Issues, extra ...string) {
	if yamlx.IsNull(n) {
		return
	}
	if !yamlx.IsMap(n) {
		issues.add(path, n, "must be a mapping")
		return
	}
	fields := map[string][]int{}
	known := append([]string(nil), extra...)
	for _, f := range reflect.VisibleFields(dst.Type()) {
		tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if tag == "" || tag == "-" || !f.IsExported() {
			continue
		}
		fields[tag] = f.Index
		known = append(known, tag)
	}
	for k, v := range yamlx.Pairs(n) {
		key := yamlx.KeyText(k)
		idx, ok := fields[key]
		if !ok {
			if !containsStr(extra, key) {
				issues.addHint(path, k, didYouMean(key, known), "unknown key %q", key)
			}
			continue
		}
		decodeValue(v, path+"."+key, dst.FieldByIndex(idx), issues)
	}
}

func decodeValue(v ast.Node, path string, fv reflect.Value, issues *Issues) {
	pt := fv.Addr().Type()
	switch {
	case pt.Implements(nodeDecoderType):
		fv.Addr().Interface().(nodeDecoder).decodeNode(v, path, issues)
	case pt.Implements(nodeUnmarshaler):
		// called directly so null reaches the type too
		if err := fv.Addr().Interface().(yaml.NodeUnmarshaler).UnmarshalYAML(v); err != nil {
			issues.add(path, v, "%s", yamlx.Message(err))
		}
	case fv.Kind() == reflect.Struct:
		decodeStruct(v, path, fv, issues)
	default:
		// decode into a scratch value so a type error leaves the layer
		// below. pointers, slices and maps are replaced whole, never
		// written through: the layer below may share them
		if fv.Kind() == reflect.Pointer {
			if yamlx.IsNull(v) {
				fv.SetZero()
				return
			}
			tmp := reflect.New(fv.Type().Elem())
			if err := yamlx.Decode(v, tmp.Interface()); err != nil {
				issues.add(path, v, "%s", yamlx.Message(err))
				return
			}
			fv.Set(tmp)
			return
		}
		tmp := reflect.New(fv.Type())
		if fv.Kind() != reflect.Slice && fv.Kind() != reflect.Map {
			tmp.Elem().Set(fv)
		}
		if err := yamlx.Decode(v, tmp.Interface()); err != nil {
			issues.add(path, v, "%s", yamlx.Message(err))
			return
		}
		fv.Set(tmp.Elem())
	}
}

func reflectElem(p any) reflect.Value { return reflect.ValueOf(p).Elem() }

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
