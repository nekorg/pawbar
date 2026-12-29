// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// onKeys are the buttons an `on:` mapping may bind, plus hover.
var onKeys = append(append(append([]string{}, module.Buttons...), module.MultiClicks...), "hover")

// parseOn parses an entry's `on:` mapping into per-button action lists.
//
// Grammar per binding:
//
//	left: toggle-mute              # verb (words after the name are args)
//	left: { run: "cmd args" }      # or run: [cmd, arg]
//	left: { notify: "hello" }
//	left: { set: compact }         # toggle a state
//	left: { cycle: [compact, full] }
//	left: [toggle-mute, {notify: done}]   # several actions
//	hover: { verb: menu, delay: 400ms }
//	right: { verb: menu, align: module end }
func parseOn(n ast.Node, path string, issues *Issues) map[string][]module.Action {
	if yamlx.IsNull(n) {
		return nil
	}
	if !yamlx.IsMap(n) {
		issues.add(path, n, "`on` must be a mapping of button to action")
		return nil
	}
	out := make(map[string][]module.Action)
	for k, v := range yamlx.Pairs(n) {
		btn := yamlx.Text(k)
		if !contains(onKeys, btn) {
			hint := didYouMean(btn, onKeys)
			// pawbar's old config called scroll buttons wheel-*.
			if scroll := strings.Replace(btn, "wheel-", "scroll-", 1); scroll != btn && contains(onKeys, scroll) {
				hint = fmt.Sprintf("did you mean %q?", scroll)
			}
			issues.addHint(path, k, hint, "unknown button %q", btn)
			continue
		}
		if yamlx.IsNull(v) { // `left: ~` explicitly unbinds an inherited default
			out[btn] = nil
			continue
		}
		acts := parseActions(v, path+"."+btn, issues)
		if btn != "hover" && slices.ContainsFunc(acts, func(a module.Action) bool { return a.Delay != nil }) {
			issues.add(path+"."+btn, v, "only hover bindings take a delay")
		}
		if len(acts) > 0 {
			out[btn] = acts
		}
	}
	return out
}

func parseActions(n ast.Node, path string, issues *Issues) []module.Action {
	switch yamlx.KindOf(n) {
	case yamlx.Seq:
		var out []module.Action
		for _, item := range yamlx.Items(n) {
			if a, ok := parseAction(item, path, issues); ok {
				out = append(out, a)
			}
		}
		return out
	default:
		if a, ok := parseAction(n, path, issues); ok {
			return []module.Action{a}
		}
		return nil
	}
}

var actionKeys = []string{"verb", "args", "run", "notify", "set", "cycle", "delay", "align"}

func parseAction(n ast.Node, path string, issues *Issues) (module.Action, bool) {
	var a module.Action
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		words := strings.Fields(yamlx.Text(n))
		if len(words) == 0 {
			issues.add(path, n, "empty action")
			return a, false
		}
		a.Verb = words[0]
		a.Args = words[1:]
		return a, true

	case yamlx.Map:
		checkKeys(n, path, actionKeys, issues)
		primaries := 0
		for k, v := range yamlx.Pairs(n) {
			switch yamlx.Text(k) {
			case "verb":
				if err := yamlx.Decode(v, &a.Verb); err != nil {
					issues.add(path, v, "bad verb: %s", yamlErr(err))
				}
				primaries++
			case "args":
				if err := yamlx.Decode(v, &a.Args); err != nil {
					issues.add(path, v, "bad args: %s", yamlErr(err))
				}
				// the decoder reads +5 as 5
				for i, it := range yamlx.Items(v) {
					if i < len(a.Args) && yamlx.KindOf(it) == yamlx.Scalar {
						a.Args[i] = yamlx.Text(it)
					}
				}
			case "run":
				if yamlx.IsSeq(v) {
					if err := yamlx.Decode(v, &a.Run); err != nil {
						issues.add(path, v, "bad run: %s", yamlErr(err))
					}
				} else {
					var s string
					if err := yamlx.Decode(v, &s); err != nil {
						issues.add(path, v, "bad run: %s", yamlErr(err))
					}
					a.Run = strings.Fields(s)
				}
				primaries++
			case "notify":
				if err := yamlx.Decode(v, &a.Notify); err != nil {
					issues.add(path, v, "bad notify: %s", yamlErr(err))
				}
				primaries++
			case "set":
				if err := yamlx.Decode(v, &a.Set); err != nil {
					issues.add(path, v, "bad set: %s", yamlErr(err))
				}
				primaries++
			case "cycle":
				if err := yamlx.Decode(v, &a.Cycle); err != nil {
					issues.add(path, v, "bad cycle: %s", yamlErr(err))
				}
				primaries++
			case "delay":
				var d module.Duration
				if err := yamlx.Decode(v, &d); err != nil {
					issues.add(path, v, "bad delay: %s", yamlErr(err))
				} else if d < 0 {
					issues.add(path, v, "delay cannot be negative")
				} else {
					a.Delay = &d
				}
			case "align":
				al, err := parseAlign(v)
				if err != nil {
					issues.add(path, v, "%s", err)
				}
				a.Align = al
			}
		}
		if primaries != 1 {
			issues.add(path, n,
				"an action needs exactly one of verb/run/notify/set/cycle, got %d", primaries)
			return a, false
		}
		return a, true

	default:
		issues.add(path, n, "an action must be a string or a mapping")
		return a, false
	}
}

// validateActions checks verb and state references of a compiled binding
// map against the module's definition and the instance's known states.
func validateActions(on map[string][]module.Action, def module.Def,
	knownStates []string, whenStates map[string]bool, path string, entry ast.Node, issues *Issues,
) {
	verbNames := make([]string, len(def.Verbs))
	for i, v := range def.Verbs {
		verbNames[i] = v.Name
	}
	for btn, acts := range on {
		p := path + ".on." + btn
		for _, a := range acts {
			if a.Align != (menu.Align{}) && !slices.ContainsFunc(def.Verbs, func(v module.VerbDef) bool { return v.Menu && v.Name == a.Verb }) {
				issues.add(p, entry, "only a verb that opens a menu takes an align")
			}
			switch {
			case a.Verb != "":
				if !contains(verbNames, a.Verb) {
					hint := didYouMean(a.Verb, verbNames)
					if r, gone := removedVerbs[def.Name][a.Verb]; gone {
						hint = r
					}
					issues.addHint(p, entry, hint,
						"module %q has no verb %q", def.Name, a.Verb)
					break
				}
				v := def.Verbs[slices.Index(verbNames, a.Verb)]
				if v.CheckArgs == nil {
					break
				}
				if err := v.CheckArgs(a.Args); err != nil {
					issues.add(p, entry, "%s: %s", a.Verb, err)
				}
			case a.Set != "" && whenStates[a.Set], len(a.Cycle) > 0 && slices.ContainsFunc(a.Cycle, func(s string) bool { return whenStates[s] }):
				issues.add(p, entry, "a state with a `when:` follows its data, a binding can't set it")
			case a.Set != "":
				if !contains(knownStates, a.Set) {
					issues.addHint(p, entry, didYouMean(a.Set, knownStates),
						"unknown state %q", a.Set)
				}
			case len(a.Cycle) > 0:
				for _, s := range a.Cycle {
					if !contains(knownStates, s) {
						issues.addHint(p, entry, didYouMean(s, knownStates),
							"unknown state %q", s)
					}
				}
			}
		}
	}
}

func contains(list []string, s string) bool { return slices.Contains(list, s) }
