// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/module"
)

// TestDocsCoverOptions compares the tables in docs/docs/options.md with the
// keys pawbar accepts, both ways.
func TestDocsCoverOptions(t *testing.T) {
	want := map[string][]string{
		"Top level":      topLevelKeys,
		"theme":          {"vars", "defaults", "modules", "menus"},
		"Module entries": append(slices.Clone(reservedEntryKeys), "item"),
		"Style keys":     blockTags,
		"font":           tagsOf(module.FontSpec{}),
		"text_size":      {"scale", "width", "fraction", "valign", "halign"},
		"tooltip":        tagsOf(module.TooltipSpec{}),
		"States":         {"when"},
		"Mouse bindings": append(slices.Clone(onKeys), actionKeys...),
		"group":          groupAllowedKeys,
		"drawer":         append(tagsOf(DrawerConfig{}), "enabled"),
		"join":           spacingKeys,
		"separator":      separatorKeys,
	}
	// these read their mapping by hand, reflection can't see the keys
	byHand := map[string][]string{
		"bar.menus.align":  {"click", "hover"},
		"bar.menus.margin": {"menu", "tooltip"},
	}
	menuStyle := tagsOf(MenuStyle{})

	doc, err := os.ReadFile("../../docs/docs/options.md")
	if err != nil {
		t.Fatal(err)
	}
	got := docKeys(string(doc))

	var walk func(typ reflect.Type, sec, prefix string)
	walk = func(typ reflect.Type, sec, prefix string) {
		for _, f := range reflect.VisibleFields(typ) {
			tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if tag == "" || tag == "-" {
				continue
			}
			key := prefix + tag
			want[sec] = append(want[sec], key)
			ft := f.Type
			val, toggle := reflect.StructField{}, false
			if ft.Kind() == reflect.Struct {
				val, toggle = ft.FieldByName("Val")
			}
			if toggle {
				ft = val.Type
			}
			// a mapping has a section of its own, or dotted keys in this one
			sub, pre := sec+"."+key, ""
			if _, ok := got[sub]; !ok {
				sub, pre = sec, key+"."
			}
			for _, k := range byHand[sec+"."+key] {
				want[sub] = append(want[sub], pre+k)
			}
			if toggle {
				want[sub] = append(want[sub], pre+"enabled")
			}
			switch {
			case ft == reflect.TypeFor[MenuStyle]():
				// its keys are listed once, above the states
			case ft.Kind() == reflect.Struct && ft.PkgPath() == typ.PkgPath() && !reflect.PointerTo(ft).Implements(nodeUnmarshaler):
				walk(ft, sub, pre)
			}
		}
	}
	walk(reflect.TypeFor[BarSettings](), "bar", "")
	walk(reflect.TypeFor[MenuTheme](), "theme.menus", "")
	if len(menuStyle) != 6 {
		t.Errorf("theme.menus styles have new keys, update the sentence above its states: %v", menuStyle)
	}

	for sec, keys := range want {
		if _, ok := got[sec]; !ok {
			t.Errorf("no section %q in options.md", sec)
			continue
		}
		for _, k := range keys {
			if !slices.Contains(got[sec], k) {
				t.Errorf("%s: %q is not listed in options.md", sec, k)
			}
		}
		for _, k := range got[sec] {
			if !slices.Contains(keys, k) {
				t.Errorf("%s: options.md lists %q, which doesn't exist", sec, k)
			}
		}
	}
	for sec := range got {
		if _, ok := want[sec]; !ok {
			t.Errorf("options.md has a table under %q that nothing checks", sec)
		}
	}
}

var codeRE = regexp.MustCompile("`([^`]+)`")

// docKeys is the keys in the first column of every table, by heading.
func docKeys(doc string) map[string][]string {
	out := map[string][]string{}
	sec := ""
	for ln := range strings.Lines(doc) {
		if strings.HasPrefix(ln, "#") {
			sec = strings.Trim(strings.TrimLeft(ln, "#"), " `\n")
			continue
		}
		if !strings.HasPrefix(ln, "|") {
			continue
		}
		for _, m := range codeRE.FindAllStringSubmatch(strings.Split(ln, "|")[1], -1) {
			out[sec] = append(out[sec], m[1])
		}
	}
	return out
}
