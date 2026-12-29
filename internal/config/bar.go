// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/internal/menus/menu"
	"github.com/nekorg/pawbar/internal/module"
	"github.com/nekorg/pawbar/internal/yamlx"
)

// BarSettings are bar-global options.
type BarSettings struct {
	// Font is the family (or proportional font spec) the panels draw with.
	Font module.FontSpec `yaml:"font"`
	// Bg sets the bar window background color, "#rrggbb[aa]", "@var", or "transparent".
	Bg string `yaml:"bg"`
	// Opacity scales the bar OS window background opacity (0.0 to 1.0).
	Opacity *float64 `yaml:"opacity"`
	// Effects are bar-wide shader effects covering the entire bar panel.
	Effects *module.Effects `yaml:"effects"`

	// Outputs selects which monitors get a bar (default: all of them).
	Outputs OutputSel `yaml:"outputs"`
	Strict  bool      `yaml:"strict"`
	// Defaults toggles the shipped module-defaults layer bar-wide
	// (default true); entries can override with their own `defaults:`.
	Defaults *bool `yaml:"defaults"`
	// ExitWithoutMonitors makes pawbar leave when the compositor reports
	// no monitors, instead of waiting for one to appear.
	ExitWithoutMonitors bool `yaml:"exit_without_monitors"`
	// FullscreenReveal promotes the bar over fullscreen windows when the
	// pointer dwells on the bar edge. Off by default.
	FullscreenReveal FullscreenReveal `yaml:"fullscreen_reveal"`
	// Text tunes how text that a cell grid cannot hold is drawn.
	Text TextSettings `yaml:"text"`

	Layout   LayoutSettings   `yaml:"layout"`
	Overflow OverflowSettings `yaml:"overflow"`
	Motion   MotionSettings   `yaml:"motion"`
	// Scroll tunes how touchpads and high resolution wheels scroll.
	Scroll ScrollSettings `yaml:"scroll"`
	// Kitty tunes the kitty instance the bars and menus draw in.
	Kitty   KittySettings `yaml:"kitty"`
	Shaders Shaders       `yaml:"shaders"`
	// Menus sizes the pool of pre-warmed menu panels.
	Menus MenuPool `yaml:"menus"`
}

// LayoutSettings place and size the bar.
type LayoutSettings struct {
	// Edge anchors the bar to a monitor edge: top (default), bottom, left, right.
	Edge string `yaml:"edge"`
	// Height is the bar thickness in cells or logical pixels ("36px").
	Height SizeSpec `yaml:"height"`
	// Rows is the number of logical cell rows in the bar (default 1).
	Rows int `yaml:"rows"`
	// Margin is room between the bar and the monitor's edges, cells or px.
	Margin module.Box `yaml:"margin"`
	// ExclusiveZone controls Wayland layer-shell space reservation (auto, none, or int).
	ExclusiveZone ExclusiveZoneSpec `yaml:"exclusive_zone"`
	// Spacing is how a side spaces its modules: gap, separator, gap_hit.
	// groups inherit it, a `join` entry overrides it at one place.
	Spacing `yaml:",inline"`
}

// OverflowSettings decide what gives when the sides do not fit.
type OverflowSettings struct {
	// Priority orders the anchors by which one is truncated first.
	Priority []string `yaml:"priority"`
	// Ellipsis marks truncated text.
	Ellipsis Toggle[Ellipsis] `yaml:"ellipsis"`
	// ShrinkMin is the floor, in columns, that an elastic placeholder
	// ({title~}) is never shrunk below.
	ShrinkMin int `yaml:"shrink_min"`
}

// Ellipsis is the overflow marker; a bare string sets its text.
type Ellipsis struct {
	Text string `yaml:"text"`
}

func (e *Ellipsis) setShorthand(s string) error {
	e.Text = s
	return nil
}

// MotionSettings tune shader easing (c.hover, c.press) and rect springs.
type MotionSettings struct {
	HoverIn  module.Duration `yaml:"hover_in"`
	HoverOut module.Duration `yaml:"hover_out"`
	Press    module.Duration `yaml:"press"`
	Spring   SpringSettings  `yaml:"spring"`
}

// ScrollSettings tune scrolling on kitty's detailed mouse reports. without
// them kitty makes every scroll a wheel click and none of this applies.
type ScrollSettings struct {
	// Smooth hands verbs that can take them the fractions of a step a
	// touchpad or high resolution wheel scrolls; everything else always
	// gets whole steps.
	Smooth bool `yaml:"smooth"`
	// Step is how far, in logical pixels, a touchpad moves for one step.
	Step float64 `yaml:"step"`
	// Momentum keeps the scrolling kitty makes up after the fingers lift.
	Momentum bool `yaml:"momentum"`
	// Acceleration scrolls a touchpad further the faster the fingers move,
	// 0 is off.
	Acceleration float64 `yaml:"acceleration"`
}

const DefaultScrollStep = 60.0

// SpringSettings tune active_rect / hover_rect spring motion.
type SpringSettings struct {
	Stiffness float64 `yaml:"stiffness"`
	// Damping defaults to critical damping for the stiffness.
	Damping *float64 `yaml:"damping"`
}

// DampingValue is the configured damping, or critical damping.
func (s SpringSettings) DampingValue() float64 {
	if s.Damping != nil {
		return *s.Damping
	}
	k := s.Stiffness
	if k <= 0 {
		k = DefaultSpringStiffness
	}
	return 2 * math.Sqrt(k)
}

const (
	DefaultHoverIn         = 45 * time.Millisecond
	DefaultHoverOut        = 90 * time.Millisecond
	DefaultPress           = 30 * time.Millisecond
	DefaultSpringStiffness = 260.0

	DefaultFullscreenRevealDelay     = 200 * time.Millisecond
	DefaultFullscreenRevealHideDelay = 250 * time.Millisecond
	DefaultFullscreenRevealDuration  = 220 * time.Millisecond
	DefaultFullscreenRevealEffect    = "reveal.drop"
)

// Shaders is the shader engine switch and its settings.
type Shaders struct{ Toggle[ShaderSettings] }

// ShaderSettings tune the shader engine.
type ShaderSettings struct {
	CompileAll    bool `yaml:"compile_all"`
	Async         bool `yaml:"async"`
	PrewarmKitty  bool `yaml:"prewarm_kitty"`
	PrewarmUnused bool `yaml:"prewarm_unused"`
	// EffectsDir overrides where user .slang files are loaded from. Empty
	// defaults to an effects/ directory next to pawbar.yaml.
	EffectsDir string `yaml:"effects_dir"`
	// PauseAnimations is the one setting here a reload applies.
	PauseAnimations PauseAnimations `yaml:"pause_animations"`
}

// FullscreenReveal is the reveal-over-fullscreen switch and its settings.
type FullscreenReveal struct{ Toggle[RevealSettings] }

// RevealSettings time and animate the fullscreen reveal.
type RevealSettings struct {
	Delay     module.Duration    `yaml:"delay"`
	HideDelay module.Duration    `yaml:"hide_delay"`
	Duration  module.Duration    `yaml:"duration"`
	Effect    RevealEffectConfig `yaml:"effect"`
}

func (r RevealSettings) Equal(o RevealSettings) bool {
	return r.Delay == o.Delay && r.HideDelay == o.HideDelay &&
		r.Duration == o.Duration && r.Effect.Equal(o.Effect)
}

// Equal reports whether both toggles are in the same state with the same
// settings; settings of an off toggle still count.
func (t Toggle[T]) Equal(o Toggle[T]) bool {
	if t.On != o.On {
		return false
	}
	if eq, ok := any(t.Val).(interface{ Equal(T) bool }); ok {
		return eq.Equal(o.Val)
	}
	return reflect.DeepEqual(t.Val, o.Val)
}

// RevealEffectConfig names the shader effect for fullscreen reveal transitions
// plus optional parameter overrides. Empty Name disables the animation.
type RevealEffectConfig struct {
	Name   string
	Params map[string]module.EffectVal
}

func (e RevealEffectConfig) Equal(o RevealEffectConfig) bool {
	if e.Name != o.Name || len(e.Params) != len(o.Params) {
		return false
	}
	for k, v := range e.Params {
		ov, ok := o.Params[k]
		if !ok || !v.Equal(ov) {
			return false
		}
	}
	return true
}

func resolveRevealEffectName(name string) string {
	switch name {
	case "drop", "slide":
		return "reveal." + name
	default:
		return name
	}
}

func (e *RevealEffectConfig) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if b, ok := yamlx.Bool(n); yamlx.IsNull(n) || ok && !b {
			*e = RevealEffectConfig{}
			return nil
		}
		if !yamlx.IsString(n) {
			return fmt.Errorf("effect must be an effect name, none, or mapping")
		}
		s := strings.TrimSpace(yamlx.Text(n))
		if s == "" || s == "none" {
			*e = RevealEffectConfig{}
			return nil
		}
		name := resolveRevealEffectName(s)
		if !effects.ValidName(name) {
			return fmt.Errorf("invalid effect name %q", s)
		}
		*e = RevealEffectConfig{Name: name}
		return nil
	case yamlx.Map:
		if yamlx.Len(n) != 1 {
			return fmt.Errorf("effect mapping must name exactly one effect")
		}
		var key, val ast.Node
		for key, val = range yamlx.Pairs(n) {
		}
		if !yamlx.IsString(key) {
			return fmt.Errorf("effect name must be a string")
		}
		name := resolveRevealEffectName(strings.TrimSpace(yamlx.Text(key)))
		if !effects.ValidName(name) {
			return fmt.Errorf("invalid effect name %q", yamlx.Text(key))
		}
		*e = RevealEffectConfig{Name: name}
		if yamlx.IsNull(val) {
			return nil
		}
		if !yamlx.IsMap(val) {
			return fmt.Errorf("effect %q parameters must be a mapping", yamlx.Text(key))
		}
		e.Params = make(map[string]module.EffectVal, yamlx.Len(val))
		for pk, pv := range yamlx.Pairs(val) {
			var ev module.EffectVal
			if err := yamlx.Decode(pv, &ev); err != nil {
				return fmt.Errorf("effect %q param %q: %w", yamlx.Text(key), yamlx.Text(pk), err)
			}
			e.Params[yamlx.KeyText(pk)] = ev
		}
		return nil
	default:
		return fmt.Errorf("effect must be an effect name, none, or mapping")
	}
}

type RasterMode string

const (
	RasterOff     RasterMode = "false"
	RasterComplex RasterMode = "complex"
	RasterLayout  RasterMode = "layout"
	RasterFull    RasterMode = "full"
)

func (m RasterMode) PixelLayout() bool { return m == RasterLayout || m == RasterFull }

func (m *RasterMode) UnmarshalYAML(n ast.Node) error {
	if on, ok := yamlx.Bool(n); ok && !on {
		*m = RasterOff
		return nil
	}
	switch v := RasterMode(yamlx.Text(n)); v {
	case RasterComplex, RasterLayout, RasterFull:
		*m = v
		return nil
	default:
		return fmt.Errorf("must be false, complex, layout or full")
	}
}

type TextSettings struct {
	Rasterize RasterMode `yaml:"rasterize"`
	// BaselineNudge shifts a rasterised run up (negative) or down by this
	// many pixels. Only needed when kitty cannot be asked for its own
	// metrics and the derived baseline lands a pixel out.
	BaselineNudge int `yaml:"baseline_nudge"`
}

// KittySettings configure the one kitty instance every panel lives in.
type KittySettings struct {
	// Config is the kitty.conf the instance uses: "inherit" for the user's
	// own (the default), "none" for kitty's built-in defaults, or a path.
	Config string `yaml:"config"`
	// Overrides are extra kitty settings (-o) for the shared instance, on
	// top of the ones pawbar needs.
	Overrides []string `yaml:"overrides"`
	// Command is the kitty binary to run.
	Command string `yaml:"command"`
}

// ConfigFile is what to pass kitty as --config: empty to inherit the user's
// kitty.conf, "NONE" to ignore it, or a path.
func (k KittySettings) ConfigFile() string {
	switch k.Config {
	case "inherit", "":
		return ""
	case "none":
		return "NONE"
	default:
		return expandHome(k.Config)
	}
}

// MenuPool sizes the pool of pre-warmed menu panels. A menu opens
// instantly out of the pool and slowly without one, so this trades memory
// for the click.
type MenuPool struct {
	// Target is how many warm panels one monitor wants: one for the menu,
	// one for the submenu that opens behind it.
	Target int `yaml:"target"`
	// Max caps the whole desktop. Unset spreads a full chain on the
	// monitor the pointer is on and one spare on each of the others; 0
	// turns pooling off and every menu cold starts.
	Max *int `yaml:"max"`
	// SwitchOnHover moves a menu that was clicked open to whichever module
	// the pointer goes to.
	SwitchOnHover bool `yaml:"switch_on_hover"`
	// Align is where along the bar a menu opens.
	Align MenuAlign `yaml:"align"`
	// Margin is the room between menus and the sides of the monitor.
	Margin MenuMargin `yaml:"margin"`
}

// MenuMargin is how far menus and tooltips stay off the monitor's edges at
// the two ends of the bar.
type MenuMargin struct {
	Menu, Tooltip module.Length
}

// UnmarshalYAML takes one length for both, or a mapping with either.
func (m *MenuMargin) UnmarshalYAML(n ast.Node) error {
	set := func(n ast.Node, to ...*module.Length) error {
		var l module.Length
		if err := l.UnmarshalYAML(n); err != nil {
			return err
		}
		if l.Value < 0 {
			return errors.New("a margin can't be negative")
		}
		for _, t := range to {
			*t = l
		}
		return nil
	}
	if !yamlx.IsMap(n) {
		return set(n, &m.Menu, &m.Tooltip)
	}
	for k, v := range yamlx.Pairs(n) {
		var err error
		switch key := yamlx.KeyText(k); key {
		case "menu":
			err = set(v, &m.Menu)
		case "tooltip":
			err = set(v, &m.Tooltip)
		default:
			err = fmt.Errorf("unknown key %q, want menu or tooltip", key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// MenuAlign is where menus opened by a click and by hovering go.
type MenuAlign struct {
	Click, Hover menu.Align
}

// UnmarshalYAML takes one align for both, or a mapping with either.
func (m *MenuAlign) UnmarshalYAML(n ast.Node) error {
	if !yamlx.IsMap(n) {
		a, err := parseAlign(n)
		if err == nil {
			m.Click, m.Hover = a, a
		}
		return err
	}
	for k, v := range yamlx.Pairs(n) {
		a, err := parseAlign(v)
		if err != nil {
			return err
		}
		switch key := yamlx.KeyText(k); key {
		case "click":
			m.Click = a
		case "hover":
			m.Hover = a
		default:
			return fmt.Errorf("unknown key %q, want click or hover", key)
		}
	}
	return nil
}

func parseAlign(n ast.Node) (menu.Align, error) {
	if !yamlx.IsScalar(n) || yamlx.IsNull(n) {
		return menu.ParseAlign("")
	}
	return menu.ParseAlign(yamlx.Text(n))
}

// PoolMax is max as the pool wants it: negative for the automatic spread.
func (m MenuPool) PoolMax() int {
	if m.Max == nil {
		return -1
	}
	return *m.Max
}

// newBar is the settings a config is decoded over.
func newBar() BarSettings {
	return BarSettings{
		FullscreenReveal: FullscreenReveal{Toggle[RevealSettings]{Val: RevealSettings{
			Delay:     module.Duration(DefaultFullscreenRevealDelay),
			HideDelay: module.Duration(DefaultFullscreenRevealHideDelay),
			Duration:  module.Duration(DefaultFullscreenRevealDuration),
			Effect:    RevealEffectConfig{Name: DefaultFullscreenRevealEffect},
		}}},
		Layout: LayoutSettings{Edge: "top", Rows: 1},
		Text:   TextSettings{Rasterize: RasterLayout},
		Overflow: OverflowSettings{
			Priority:  []string{"right", "left", "middle"},
			Ellipsis:  Toggle[Ellipsis]{On: true, Val: Ellipsis{Text: "…"}},
			ShrinkMin: 3,
		},
		Motion: MotionSettings{
			HoverIn:  module.Duration(DefaultHoverIn),
			HoverOut: module.Duration(DefaultHoverOut),
			Press:    module.Duration(DefaultPress),
			Spring:   SpringSettings{Stiffness: DefaultSpringStiffness},
		},
		Scroll:  ScrollSettings{Smooth: true, Step: DefaultScrollStep},
		Kitty:   KittySettings{Config: "inherit", Command: "kitty"},
		Shaders: Shaders{Toggle[ShaderSettings]{Val: ShaderSettings{PrewarmKitty: true}}},
		Menus: MenuPool{Target: 2, Align: MenuAlign{
			Click: menu.Align{To: menu.ToPointer, Edge: menu.AlignStart},
			Hover: menu.Align{To: menu.ToModule, Edge: menu.AlignCenter},
		}, Margin: MenuMargin{
			Menu:    module.Length{Value: 12, Px: true},
			Tooltip: module.Length{Value: 12, Px: true},
		}},
	}
}

// fillDefaults derives the settings that depend on others or on the
// environment; run it on a copy after every decode.
func (b *BarSettings) fillDefaults() {
	if !b.Layout.Height.IsSet() && b.Layout.Rows > 1 {
		b.Layout.Height = SizeSpec{Value: b.Layout.Rows, set: true}
	}
	if kittyCommand != "" {
		b.Kitty.Command = kittyCommand
	}
	b.Layout.Height.fillDefaults()
	b.Layout.ExclusiveZone.fillDefaults()
	b.Outputs.fillDefaults()
}

// ResolveEffectsDir returns where user .slang files live: effects_dir
// when set (expanding ~ and resolving relative paths against cfgPath), else
// an effects/ directory beside cfgPath.
func (b BarSettings) ResolveEffectsDir(cfgPath string) string {
	base := filepath.Dir(cfgPath)
	p := expandHome(b.Shaders.Val.EffectsDir)
	switch {
	case p == "":
		return filepath.Join(base, "effects")
	case filepath.IsAbs(p):
		return p
	default:
		return filepath.Join(base, p)
	}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Join(os.Getenv("HOME"), p[1:])
	}
	return p
}

func (b *BarSettings) validate(n ast.Node, issues *Issues) {
	at := func(path ...string) ast.Node {
		cur := n
		for _, k := range path {
			next := yamlx.Sub(cur, k)
			if next == nil {
				return cur
			}
			cur = next
		}
		return cur
	}
	l := b.Layout
	switch l.Edge {
	case "top", "bottom", "left", "right":
	default:
		issues.add("bar.layout.edge", at("layout", "edge"),
			`invalid edge %q, valid options are: ["top", "bottom", "left", "right"]`, l.Edge)
	}
	if l.Margin.Negative() {
		issues.add("bar.layout.margin", at("layout", "margin"), "cannot be negative: kitty clamps panel margins to 0")
	}
	l.Height.validate(at("layout", "height"), issues)
	if l.Rows < 1 || l.Rows > 8 {
		issues.add("bar.layout.rows", at("layout", "rows"), "must be between 1 and 8, got %d", l.Rows)
	}
	if b.Opacity != nil && (*b.Opacity < 0 || *b.Opacity > 1) {
		issues.add("bar.opacity", at("opacity"), "must be between 0 and 1, got %v", *b.Opacity)
	}
	if b.Bg != "" {
		if _, err := ParseSurfaceColor(b.Bg); err != nil {
			issues.add("bar.bg", at("bg"), "%v", err)
		}
	}
	m := b.Motion
	for _, d := range []struct {
		key string
		v   module.Duration
	}{{"hover_in", m.HoverIn}, {"hover_out", m.HoverOut}, {"press", m.Press}} {
		if d.v < 0 {
			issues.add("bar.motion."+d.key, at("motion", d.key), "cannot be negative, got %v", d.v.Go())
		}
	}
	if m.Spring.Stiffness <= 0 {
		issues.add("bar.motion.spring.stiffness", at("motion", "spring", "stiffness"),
			"must be positive, got %v", m.Spring.Stiffness)
	}
	if m.Spring.Damping != nil && *m.Spring.Damping <= 0 {
		issues.add("bar.motion.spring.damping", at("motion", "spring", "damping"),
			"must be positive, got %v", *m.Spring.Damping)
	}
	if b.Scroll.Acceleration < 0 {
		issues.add("bar.scroll.acceleration", at("scroll", "acceleration"), "cannot be negative, got %v", b.Scroll.Acceleration)
	}
	if b.Scroll.Step <= 0 {
		issues.add("bar.scroll.step", at("scroll", "step"), "must be positive, got %v", b.Scroll.Step)
	}
	if b.Text.BaselineNudge < -64 || b.Text.BaselineNudge > 64 {
		issues.add("bar.text.baseline_nudge", at("text", "baseline_nudge"),
			"must be within a cell, got %d pixels", b.Text.BaselineNudge)
	}
	if b.Menus.Target < 0 {
		issues.add("bar.menus.target", at("menus", "target"), "cannot be negative, got %d", b.Menus.Target)
	}
	if b.Menus.Max != nil && *b.Menus.Max < 0 {
		issues.add("bar.menus.max", at("menus", "max"), "cannot be negative, got %d", *b.Menus.Max)
	}
	b.Outputs.validate(at("outputs"), issues)
	r := b.FullscreenReveal.Val
	for _, d := range []struct {
		key string
		v   module.Duration
	}{{"delay", r.Delay}, {"hide_delay", r.HideDelay}, {"duration", r.Duration}} {
		if d.v < 0 {
			issues.add("bar.fullscreen_reveal."+d.key, at("fullscreen_reveal", d.key),
				"cannot be negative, got %v", d.v.Go())
		}
	}
	o := b.Overflow
	if o.ShrinkMin < 1 {
		issues.add("bar.overflow.shrink_min", at("overflow", "shrink_min"),
			"must be at least 1 column, got %d", o.ShrinkMin)
	}
	pn := at("overflow", "priority")
	if len(o.Priority) != 3 {
		issues.add("bar.overflow.priority", pn, "exactly 3 anchors needed, %d provided", len(o.Priority))
		return
	}
	set := map[string]bool{"left": false, "middle": false, "right": false}
	for _, a := range o.Priority {
		if _, ok := set[a]; !ok {
			issues.add("bar.overflow.priority", pn,
				`invalid anchor %q, valid options are: ["left", "middle", "right"]`, a)
			return
		}
		if set[a] {
			issues.add("bar.overflow.priority", pn, "%q listed twice", a)
			return
		}
		set[a] = true
	}
}

func (s Shaders) Equal(o Shaders) bool                   { return s.Toggle.Equal(o.Toggle) }
func (f FullscreenReveal) Equal(o FullscreenReveal) bool { return f.Toggle.Equal(o.Toggle) }

// kittyCommand overrides bar.kitty.command, from --kitty-cmd
var kittyCommand string

// SetKittyCommand overrides bar.kitty.command for every config read after
// it; empty restores the config's own.
func SetKittyCommand(cmd string) { kittyCommand = cmd }
