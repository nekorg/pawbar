// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package ws

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

//go:embed ws.yaml
var defaults []byte

type Options struct {
	// CurrentOnly renders only what is on screen: the focused workspace,
	// plus the displayed one on any other monitor being shown. Toggle it
	// at runtime with a user state that overrides it, e.g.:
	//
	//	states:
	//	  focus: { current_only: true }
	//	on:
	//	  right: { cycle: [focus] }
	CurrentOnly bool `yaml:"current_only"`
	// Monitor selects whose workspaces to show: "self" (the monitor this
	// bar is on), "all", or an output name.
	Monitor string `yaml:"monitor"`
	// Persistent workspaces show even when they don't exist: a list for
	// every bar, or a mapping of output name to list. Where the compositor
	// places one itself, that wins.
	Persistent Persistent `yaml:"persistent"`
	// Show decides per workspace whether it is drawn, an expression over
	// the placeholders and `states`; empty shows everything.
	Show Show `yaml:"show"`
	// Sort orders the workspaces: compositor, number or name.
	Sort string `yaml:"sort"`
}

const (
	sortCompositor = "compositor"
	sortNumber     = "number"
	sortName       = "name"
)

type data struct {
	ID      int    `ph:"id" doc:"compositor workspace id"`
	Name    string `ph:"name" doc:"workspace name, without special:"`
	Num     int    `ph:"num" doc:"number the name starts with (1 in 1:web), -1 for none"`
	Label   string `ph:"label" doc:"name without its number (web in 1:web)"`
	Monitor string `ph:"monitor" doc:"output the workspace is on"`
	Windows int    `ph:"windows" doc:"how many windows it holds"`
}

// env is what `show:` sees
func (d data) env(states map[string]bool) map[string]any {
	return map[string]any{
		"id": d.ID, "name": d.Name, "num": d.Num, "label": d.Label,
		"monitor": d.Monitor, "windows": d.Windows, "states": states,
	}
}

// per-segment states
var (
	urgent     = module.State("urgent", "workspace has an urgent window (per segment)")
	active     = module.State("active", "the focused workspace (per segment)")
	visible    = module.State("visible", "on screen on its monitor, but not focused (per segment)")
	special    = module.State("special", "a special/scratchpad workspace (per segment)")
	empty      = module.State("empty", "holds no windows (per segment)")
	occupied   = module.State("occupied", "holds at least one window (per segment)")
	persistent = module.State("persistent", "persistent, by the compositor or `persistent:` (per segment)")
)

var wsStates = []module.StateDef{urgent, active, visible, special, empty, occupied, persistent}

func stateNames() []string {
	out := make([]string, len(wsStates))
	for i, s := range wsStates {
		out[i] = s.Name
	}
	return out
}

// Persistent is the `persistent:` option.
type Persistent struct {
	// All go on every bar, PerOutput only on the named output's
	All       []string
	PerOutput map[string][]string
}

func (p *Persistent) UnmarshalYAML(n ast.Node) error {
	*p = Persistent{}
	names := func(n ast.Node, where string) ([]string, error) {
		if yamlx.IsNull(n) {
			return nil, nil
		}
		if !yamlx.IsSeq(n) {
			return nil, fmt.Errorf("%s must be a list of workspace names", where)
		}
		var out []string
		for _, it := range yamlx.Items(n) {
			if !yamlx.IsScalar(it) || yamlx.IsNull(it) {
				return nil, fmt.Errorf("%s: a workspace is a name or a number", where)
			}
			out = append(out, yamlx.Text(it))
		}
		return out, nil
	}
	switch {
	case yamlx.IsNull(n):
		return nil
	case yamlx.IsSeq(n):
		all, err := names(n, "persistent")
		p.All = all
		return err
	case yamlx.IsMap(n):
		p.PerOutput = map[string][]string{}
		for k, v := range yamlx.Pairs(n) {
			list, err := names(v, "persistent."+yamlx.Text(k))
			if err != nil {
				return err
			}
			p.PerOutput[yamlx.Text(k)] = list
		}
		return nil
	}
	return fmt.Errorf("persistent must be a list of workspaces, or a mapping of output name to one")
}

func (p Persistent) MarshalYAML() (any, error) {
	if p.PerOutput != nil {
		return p.PerOutput, nil
	}
	if p.All == nil {
		return []string{}, nil
	}
	return p.All, nil
}

// on lists the persistent workspaces for one output
func (p Persistent) on(output string) []string {
	return append(slices.Clone(p.All), p.PerOutput[output]...)
}

// Show is the `show:` option.
type Show struct {
	cond *module.Condition
}

func (s *Show) UnmarshalYAML(n ast.Node) error {
	*s = Show{}
	if yamlx.IsNull(n) {
		return nil
	}
	if !yamlx.IsString(n) {
		return fmt.Errorf("show takes an expression, like `windows > 0 || states.active`")
	}
	src := yamlx.Text(n)
	if src == "" {
		return nil
	}
	c, err := module.CompileCondition(src)
	if err != nil {
		return err
	}
	for _, ref := range c.Refs("states") {
		if !slices.Contains(stateNames(), ref) {
			return fmt.Errorf("show: ws has no state %q (it has %v)", ref, stateNames())
		}
	}
	known := slices.Sorted(maps.Keys(data{}.env(nil)))
	for _, v := range c.Vars() {
		if !slices.Contains(known, v) {
			return fmt.Errorf("show: ws has no placeholder %q (it has %v)", v, known)
		}
	}
	s.cond = c
	return nil
}

func (s Show) MarshalYAML() (any, error) {
	if s.cond == nil {
		return "", nil
	}
	return s.cond.String(), nil
}

func init() {
	module.Define(func() *wsModule { return &wsModule{} }, module.Def{
		Name:            "ws",
		Doc:             "workspaces (hyprland, i3/sway); click a workspace to switch",
		States:          wsStates,
		Items:           true,
		Defaults:        defaults,
		AttachedEffects: []string{"spring"},
	},
		module.Verb("goto", "switch to the workspace under the pointer", (*wsModule).gotoWS),
		module.Verb("goto-here", "bring the workspace under the pointer to this bar's monitor and switch to it", (*wsModule).gotoHere),
		module.Verb("next", "switch to the next workspace shown; args: [wrap] to go round", (*wsModule).next, module.WrapArg),
		module.Verb("prev", "switch to the previous workspace shown; args: [wrap] to go round", (*wsModule).prev, module.WrapArg),
	)
}
