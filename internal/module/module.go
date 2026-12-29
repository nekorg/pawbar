// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"image"
	"sort"
	"sync"

	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// Instance is a module instance as the runtime drives it, the erased form
// Define builds from a typed module. Runtime use.
type Instance interface {
	Init(ctx *CtxCore) error
	Render(w *WriterCore)
	Hooks() Hooks
}

// Hooks are an instance's optional callbacks, nil when its module does not
// implement them. Runtime use.
type Hooks struct {
	Mouse  func(ctx *CtxCore, ev Mouse)
	Hover  func(ctx *CtxCore, entered bool, region string)
	State  func(ctx *CtxCore)
	Config func(ctx *CtxCore) error
	Stop   func(ctx *CtxCore)
	// Motion says Mouse also wants "motion", the newest one when they come
	// faster than the module takes them.
	Motion bool
}

// Mouse is a data-only mouse event.
type Mouse struct {
	Button string // "left", "right", "middle", "scroll-up", "scroll-down", "scroll-left", "scroll-right"
	Kind   string // "press", "release", "motion"
	Region string // Region of the segment under the pointer, if any
	Col    int    // bar column of the pointer
	XPixel int
	YPixel int
	// Module is the box of the item under the pointer, or of the module.
	Module image.Rectangle
}

// Anchor is where a menu opened by this event should go.
func (m Mouse) Anchor() menu.Anchor {
	return menu.Anchor{XPixel: m.XPixel, YPixel: m.YPixel, Module: m.Module}
}

// Buttons that a config `on:` mapping (and Mouse.Button) may use, plus the
// pseudo-button "hover".
var Buttons = []string{
	"left", "right", "middle",
	"scroll-up", "scroll-down", "scroll-left", "scroll-right",
}

// MultiClicks are the `on:` keys for double and triple clicks, never a
// Mouse.Button.
var MultiClicks = []string{
	"double-left", "triple-left",
	"double-right", "triple-right",
	"double-middle", "triple-middle",
}

// Action is one bound reaction to a mouse button or hover. Exactly one
// field group is used per action; config parsing validates that.
type Action struct {
	Verb   string   // invoke a module verb, with Args
	Args   []string //
	Run    []string // spawn a command (argv)
	Notify string   // send a desktop notification
	Set    string   // toggle a user-defined state
	Cycle  []string // cycle through user-defined states (off -> [0] -> [1] -> ... -> off)

	// Delay is how long the pointer rests before a hover action runs, nil
	// for the default.
	Delay *Duration
	// Align is where the menu a verb opens goes, zero for bar.menus.align.
	Align menu.Align
}

// Kind describes a placeholder's value type, for documentation and spec
// validation.
type Kind int

const (
	KindString Kind = iota
	KindNumber
	KindTime
	KindBool
)

// Placeholder documents one value a module exposes to format strings.
type Placeholder struct {
	Name string
	Doc  string
	Kind Kind
}

// VerbDef declares a named action a module implements ("toggle-mute",
// "goto"). Config references verbs by name; unknown names are config
// errors.
type VerbDef struct {
	Name string
	Doc  string
	// Smooth verbs take fractions of a step, see VerbArgs.Steps.
	Smooth bool
	// Menu verbs open a menu, see Menu.
	Menu bool
	// CheckArgs reports arguments the verb can't take, nil allows any.
	CheckArgs func(args []string) error
}

// VerbArgs carries the invocation context of a verb.
type VerbArgs struct {
	Args   []string // extra words from the config binding
	Button string   // the `on:` key that ran this ("left", "scroll-up", "hover")
	Region string   // region under the pointer when mouse-invoked
	XPixel int      // pointer position when mouse-invoked, 0 otherwise
	YPixel int
	// Steps is how many of its steps a smooth verb takes: a touchpad or a
	// high resolution wheel scrolls a fraction at a time. 0 means 1, and
	// it is always 0 for verbs that are not smooth.
	Steps float64
	// Hover says the pointer resting on the module ran this, not a click.
	Hover bool
	// Module is the box of the item under the pointer, or of the module,
	// when mouse-invoked.
	Module image.Rectangle
	// Align is the binding's align, zero without one.
	Align menu.Align
}

// StepCount is Steps with 0 read as 1.
func (a VerbArgs) StepCount() float64 {
	if a.Steps == 0 {
		return 1
	}
	return a.Steps
}

// Anchor is where a menu opened by this verb should go.
func (a VerbArgs) Anchor() menu.Anchor {
	return menu.Anchor{XPixel: a.XPixel, YPixel: a.YPixel, Hover: a.Hover, Module: a.Module, Align: a.Align}
}

// Def is a module's complete registration: identity, constructor, and the
// static metadata (options, states, placeholders, verbs, defaults) that
// config validation and documentation are built from. Define fills New,
// HandlesMouse, Options, Placeholders and Verbs from the module's types.
type Def struct {
	Name string
	Doc  string
	// Spacer marks the module as a visual gap (e.g. space, sep): its edge
	// cells donate their module-facing half to an adjacent non-spacer
	// module, widening that module's click hitbox.
	Spacer bool
	// New returns a fresh, un-initialized module instance.
	New func() Instance
	// effects attached by the module itself, subject to the configured effects block
	AttachedEffects []string
	// handles mouse input without a configured binding (implements
	// MouseHandler)
	HandlesMouse bool
	// Options returns a pointer to a zero value of the module's options
	// struct (yaml-tagged). Nil for modules without options.
	Options func() any
	// States lists condition states the module sets; declaration order is
	// their merge priority.
	States []StateDef
	// Items marks a module that draws several items, one per Text, Raw or
	// Icon call (workspaces, tray icons). It takes an `item:` block, and
	// its States are per item: set them on each segment with States.
	Items bool
	// Placeholders lists the format-string values Render provides.
	Placeholders []Placeholder
	// OpenData marks a module whose placeholder names are only known at
	// runtime (data type P): formats aren't checked against Placeholders.
	OpenData bool
	// Verbs lists the named actions the module handles.
	Verbs []VerbDef
	// Defaults is the module's shipped default configuration: a yaml
	// mapping in exactly the user entry schema (style keys, option keys,
	// `states:`, `on:`), usually a go:embed-ed <name>.yaml. It is the
	// bottom layer of the config cascade; users can override any key or
	// drop the whole layer with `defaults: false`.
	Defaults []byte
	// Plugin is set on modules that come from a plugin.
	Plugin *PluginDef
}

// PluginDef is what config needs to know about a plugin beyond its Def.
type PluginDef struct {
	// Dir is the plugin's folder.
	Dir string
	// Problem is why the plugin can't be used, "" when it can.
	Problem string
	// Rev changes when the manifest does.
	Rev string
	// Fixed are the options a state can't change.
	Fixed []string
	// Check looks for option values the types let through.
	Check func(opts any) error
}

var (
	registryMu sync.RWMutex
	registry   = make(map[string]Def)
)

// Register adds a module definition; it panics on duplicate or anonymous
// registrations (registration happens in init functions).
func Register(def Def) {
	if def.Name == "" {
		panic("module.Register: empty name")
	}
	if def.New == nil {
		panic(fmt.Sprintf("module.Register(%q): nil New", def.Name))
	}
	if len(def.Defaults) > 0 {
		doc, err := yamlx.Parse(def.Defaults)
		if err != nil {
			panic(fmt.Sprintf("module.Register(%q): invalid defaults yaml: %v", def.Name, err))
		}
		if doc != nil && !yamlx.IsMap(doc) {
			panic(fmt.Sprintf("module.Register(%q): defaults yaml must be a mapping", def.Name))
		}
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[def.Name]; dup {
		panic(fmt.Sprintf("module.Register(%q): already registered", def.Name))
	}
	registry[def.Name] = def
}

// SetPlugins replaces every module that comes from a plugin. A plugin that
// takes a built-in module's name is left out and returned.
func SetPlugins(defs []Def) (taken []Def) {
	registryMu.Lock()
	defer registryMu.Unlock()
	for name, d := range registry {
		if d.Plugin != nil {
			delete(registry, name)
		}
	}
	for _, d := range defs {
		if _, dup := registry[d.Name]; dup {
			taken = append(taken, d)
			continue
		}
		registry[d.Name] = d
	}
	return taken
}

// Lookup returns the registered definition for name.
func Lookup(name string) (Def, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	d, ok := registry[name]
	return d, ok
}

// Names returns all registered module names, sorted.
func Names() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
