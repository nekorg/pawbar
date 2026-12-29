// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package builtin

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nekorg/pawbar/internal/config"
	"github.com/nekorg/pawbar/internal/module"
)

func TestBuiltinsRegistered(t *testing.T) {
	for _, n := range []string{"clock", "volume", "ws"} {
		if _, ok := module.Lookup(n); !ok {
			t.Errorf("module %q not registered", n)
		}
	}
	// sep, space and gap became the join entry; an old config must fail
	// loudly rather than find something else under those names.
	for _, n := range []string{"sep", "space", "gap"} {
		if _, ok := module.Lookup(n); ok {
			t.Errorf("module %q should have been removed", n)
		}
	}
}

// TestShippedDefaultsCompile compiles every registered module as a bare
// entry, proving each shipped defaults yaml is clean: no unknown keys, bad
// colors, broken formats, or bindings to undeclared verbs/states.
func TestShippedDefaultsCompile(t *testing.T) {
	// options a module deliberately ships without
	required := map[string]string{"exec": `{command: "true"}`}
	for _, name := range module.Names() {
		src := fmt.Sprintf("right: [%s]\n", name)
		if opts, ok := required[name]; ok {
			src = fmt.Sprintf("right: [{%s: %s}]\n", name, opts)
		}
		f, issues := config.Load([]byte(src), name+".yaml")
		bar, ci := config.Compile(f)
		issues = append(issues, ci...)
		if len(issues) > 0 {
			t.Errorf("%s: shipped defaults do not compile: %v", name, issues.Err())
			continue
		}
		if bar.Right[0].Err != nil {
			t.Errorf("%s: instance error: %v", name, bar.Right[0].Err)
		}
	}
}

// TestDocsCoverModules wants a page in docs/docs/modules for every module,
// with its defaults verbatim and every option, placeholder, state and verb,
// and a link to it from the overview, the option list and the sidebar.
func TestDocsCoverModules(t *testing.T) {
	const docs = "../../../docs/"
	read := func(path string) string {
		b, err := os.ReadFile(docs + path)
		if err != nil {
			t.Error(err)
		}
		return string(b)
	}
	lists := map[string]string{}
	for _, p := range []string{"docs/modules.md", "docs/options.md", "vitepress.config.mts"} {
		lists[p] = read(p)
	}
	want := map[string]bool{}
	for _, name := range module.Names() {
		want[name+".md"] = true
		def, _ := module.Lookup(name)
		page := read("docs/modules/" + name + ".md")
		miss := func(kind, text string) {
			if !strings.Contains(page, text) {
				t.Errorf("%s: %s %q is not on its page", name, kind, text)
			}
		}
		miss("defaults", strings.TrimSpace(string(def.Defaults)))
		for _, key := range optionKeys(def) {
			miss("option", "`"+key+"`")
		}
		for _, ph := range def.Placeholders {
			miss("placeholder", "`{"+ph.Name+"}`")
		}
		for _, st := range def.States {
			miss("state", "`"+st.Name+"`")
		}
		for _, vb := range def.Verbs {
			miss("verb", "`"+vb.Name+"`")
		}
		for p, text := range lists {
			if !strings.Contains(text, "/docs/modules/"+name+"'") && !strings.Contains(text, "/docs/modules/"+name+")") {
				t.Errorf("%s: no link to its page in docs/%s", name, p)
			}
		}
	}
	pages, err := os.ReadDir(docs + "docs/modules")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range pages {
		if !want[e.Name()] {
			t.Errorf("docs/docs/modules/%s is about no module", e.Name())
		}
	}
}

// optionKeys reflects a module's option struct for its yaml keys.
func optionKeys(def module.Def) []string {
	if def.Options == nil {
		return nil
	}
	v := reflect.ValueOf(def.Options())
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	var keys []string
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		key, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
		if key == "" || key == "-" {
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

// every config in docs/examples must compile without an issue
func TestExampleConfigsCompile(t *testing.T) {
	files, _ := filepath.Glob("../../../docs/examples/*/pawbar.yaml")
	if len(files) == 0 {
		t.Fatal("no configs in docs/examples")
	}
	for _, file := range append(files, "../../../docs/examples/pawbar.yaml") {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		f, issues := config.Load(src, file)
		bar, ci := config.Compile(f)
		issues = append(issues, ci...)
		if len(issues) > 0 {
			t.Errorf("%s: %v", file, issues.Err())
			continue
		}
		for _, inst := range bar.Instances() {
			if inst.Err != nil {
				t.Errorf("%s: instance %s: %v", file, inst.Name, inst.Err)
			}
		}
	}
}

func TestItemOptions(t *testing.T) {
	for _, tc := range []struct{ entry, want string }{
		{`tray: {item: {padding: 5px}}`, ""},
		{`tray: {fit: canvas}`, ""},
		{`tray: {fit: stretch}`, "drawing or canvas"},
		{`tray: {trim: false}`, "fit: canvas"},
		{`tray: {icon_size: 24}`, "item.padding"},
		{`ws: {states: {active: {bold: true}}}`, "item.states"},
		{`ws: {item: {effects: {spring: false}}}`, ""},
		{`ws: {effects: {spring: false}}`, "item.effects"},
		{`ws: {gap: {format: "|"}}`, "separator"},
	} {
		f, issues := config.Load([]byte("left: [{"+tc.entry+"}]"), "items.yaml")
		_, ci := config.Compile(f)
		issues = append(issues, ci...)
		if (tc.want == "") != (len(issues) == 0) || len(issues) > 0 && !strings.Contains(issues.Err().Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.entry, tc.want, issues.Err())
		}
		if tc.want == "" && strings.HasPrefix(tc.entry, "ws:") && f.RequiredEffects()["spring"] {
			t.Error("disabled spring is still required")
		}
	}
}
