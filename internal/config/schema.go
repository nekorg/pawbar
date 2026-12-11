// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nekorg/pawbar/internal/effects"
	"github.com/nekorg/pawbar/pkg/module"
	"gopkg.in/yaml.v3"
)

// File is a parsed (but not yet compiled) pawbar.yaml.
type File struct {
	Bar    BarSettings
	Theme  Theme
	Left   []ModuleEntry
	Middle []ModuleEntry
	Right  []ModuleEntry
	// Outputs holds the per-output `outputs:` sections, applied over the
	// rest of the document by For.
	Outputs map[string]*Override

	Path string
	// Output is the monitor this File was specialised for by For, empty
	// for the base document.
	Output string
}

// BarSettings are bar-global options.
type BarSettings struct {
	TruncatePriority []string `yaml:"truncate_priority"`
	EnableEllipsis   *bool    `yaml:"enable_ellipsis"`
	Ellipsis         string   `yaml:"ellipsis"`
	Strict           bool     `yaml:"strict"`
	// Gap is inserted between adjacent non-empty modules on a side.
	// Empty (the default) keeps modules flush, as before; an explicit
	// `gap` entry is never padded with it, so writing one overrides this
	// at that join.
	Gap string `yaml:"gap"`
	// ShrinkMin is the floor, in columns, that an elastic placeholder
	// ({title~}) is never shrunk below.
	ShrinkMin int `yaml:"shrink_min"`
	// Defaults toggles the shipped module-defaults layer bar-wide
	// (default true); entries can override with their own `defaults:`.
	Defaults *bool `yaml:"defaults"`
	// Outputs selects which monitors get a bar (default: all of them).
	Outputs OutputSel `yaml:"outputs"`
	// Kitty tunes the kitty processes the bars and menus draw in.
	Kitty KittySettings `yaml:"kitty"`
	// Menus sizes the pool of pre-warmed menu panels.
	Menus MenuSettings `yaml:"menus"`
	// ExitWithoutMonitors makes pawbar leave when the compositor reports
	// no monitors, instead of waiting for one to appear.
	ExitWithoutMonitors bool           `yaml:"exit_without_monitors"`
	Shaders             ShaderSettings `yaml:"shaders"`
	// EffectsDir overrides where user .slang files are loaded from. Empty
	// defaults to an effects/ directory next to pawbar.yaml.
	EffectsDir string `yaml:"effects_dir"`
	// Font is the family (or proportional font spec) the panels draw with.
	Font module.FontSpec `yaml:"font"`
	// Rows is the number of logical cell rows in the bar (default 1).
	Rows int `yaml:"rows"`
	// Text tunes how text that a cell grid cannot hold is drawn.
	Text TextSettings `yaml:"text"`
	// FullscreenReveal promotes the bar over fullscreen windows when the
	// pointer dwells on the bar edge. Off by default.
	FullscreenReveal FullscreenRevealSettings `yaml:"fullscreen_reveal"`
	// Edge anchors the bar to a monitor edge: top (default), bottom, left, right.
	Edge string `yaml:"edge"`
	// Margin offsets the bar from monitor edges in logical pixels.
	Margin MarginSettings `yaml:"margin"`
	// Height is the bar thickness in cells or logical pixels ("36px").
	Height SizeSpec `yaml:"height"`
	// ExclusiveZone controls Wayland layer-shell space reservation (auto, none, or int).
	ExclusiveZone ExclusiveZoneSpec `yaml:"exclusive_zone"`
	// Opacity scales the bar OS window background opacity (0.0 to 1.0).
	Opacity *float64 `yaml:"opacity"`
	// Bg sets the bar window background color, "#rrggbb[aa]", "@var", or "transparent".
	Bg string `yaml:"bg"`
	// Effects are bar-wide shader effects covering the entire bar panel.
	Effects *module.Effects `yaml:"effects"`
	// HoverInMs, HoverOutMs, PressMs set CPU half-life easing for shader c.hover / c.press.
	HoverInMs  *int `yaml:"hover_in_ms"`
	HoverOutMs *int `yaml:"hover_out_ms"`
	PressMs    *int `yaml:"press_ms"`
	// SpringStiffness and SpringDamping tune active_rect / hover_rect spring motion.
	SpringStiffness *float64 `yaml:"spring_stiffness"`
	SpringDamping   *float64 `yaml:"spring_damping"`
}

const (
	DefaultHoverInMs       = 45
	DefaultHoverOutMs      = 90
	DefaultPressMs         = 30
	DefaultSpringStiffness = 260.0
)

// a shader settings map enables shaders by default.
type ShaderSettings struct {
	Enabled       bool  `yaml:"enabled"`
	CompileAll    bool  `yaml:"compile_all"`
	Async         bool  `yaml:"async"`
	PrewarmKitty  *bool `yaml:"prewarm_kitty"`
	PrewarmUnused bool  `yaml:"prewarm_unused"`
}

func (s ShaderSettings) PrewarmKittyEnabled() bool {
	return s.PrewarmKitty == nil || *s.PrewarmKitty
}

func (s ShaderSettings) Equal(o ShaderSettings) bool {
	return s.Enabled == o.Enabled &&
		s.CompileAll == o.CompileAll &&
		s.Async == o.Async &&
		s.PrewarmKittyEnabled() == o.PrewarmKittyEnabled() &&
		s.PrewarmUnused == o.PrewarmUnused
}

func (s *ShaderSettings) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var on bool
		if err := n.Decode(&on); err != nil {
			return err
		}
		*s = ShaderSettings{Enabled: on}
	case yaml.MappingNode:
		for k := range mappingPairs(n) {
			switch k.Value {
			case "enabled", "compile_all", "async", "prewarm_kitty", "prewarm_unused":
			default:
				return fmt.Errorf("shaders: unknown key %q", k.Value)
			}
		}
		type settings ShaderSettings
		raw := settings{
			Enabled:       true,
			CompileAll:    s.CompileAll,
			Async:         s.Async,
			PrewarmKitty:  s.PrewarmKitty,
			PrewarmUnused: s.PrewarmUnused,
		}
		if err := n.Decode(&raw); err != nil {
			return err
		}
		*s = ShaderSettings(raw)
	default:
		return fmt.Errorf("shaders must be a bool or mapping")
	}
	return nil
}

const (
	DefaultFullscreenRevealDelay     = 200 * time.Millisecond
	DefaultFullscreenRevealHideDelay = 250 * time.Millisecond
	DefaultFullscreenRevealDuration  = 220 * time.Millisecond
	DefaultFullscreenRevealEffect    = "reveal.beam"
)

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
	case "beam", "drop", "holo", "slide":
		return "reveal." + name
	default:
		return name
	}
}

func (e *RevealEffectConfig) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" || (n.Tag == "!!bool" && n.Value == "false") {
			e.Name = ""
			e.Params = nil
			return nil
		}
		if n.Tag != "!!str" {
			return fmt.Errorf("effect must be an effect name, none, or mapping")
		}
		s := strings.TrimSpace(n.Value)
		if s == "" || s == "none" {
			e.Name = ""
			e.Params = nil
			return nil
		}
		name := resolveRevealEffectName(s)
		if !effects.ValidName(name) {
			return fmt.Errorf("invalid effect name %q", s)
		}
		e.Name = name
		e.Params = nil
		return nil
	case yaml.MappingNode:
		if len(n.Content) != 2 {
			return fmt.Errorf("effect mapping must name exactly one effect")
		}
		key, val := n.Content[0], n.Content[1]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
			return fmt.Errorf("effect name must be a string")
		}
		name := resolveRevealEffectName(strings.TrimSpace(key.Value))
		if !effects.ValidName(name) {
			return fmt.Errorf("invalid effect name %q", key.Value)
		}
		e.Name = name
		if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
			e.Params = nil
			return nil
		}
		if val.Kind != yaml.MappingNode {
			return fmt.Errorf("effect %q parameters must be a mapping", key.Value)
		}
		params := make(map[string]module.EffectVal, len(val.Content)/2)
		for i := 0; i < len(val.Content); i += 2 {
			pk, pv := val.Content[i], val.Content[i+1]
			var ev module.EffectVal
			if err := pv.Decode(&ev); err != nil {
				return fmt.Errorf("effect %q param %q: %w", key.Value, pk.Value, err)
			}
			params[pk.Value] = ev
		}
		e.Params = params
		return nil
	default:
		return fmt.Errorf("effect must be an effect name, none, or mapping")
	}
}

// FullscreenRevealSettings controls revealing the bar over fullscreen windows.
type FullscreenRevealSettings struct {
	Enabled   bool               `yaml:"enabled"`
	Delay     time.Duration      `yaml:"delay"`
	HideDelay time.Duration      `yaml:"hide_delay"`
	Duration  time.Duration      `yaml:"duration"`
	Effect    RevealEffectConfig `yaml:"effect"`

	delaySet     bool
	hideDelaySet bool
	durationSet  bool
	effectSet    bool
}

func (f FullscreenRevealSettings) Equal(o FullscreenRevealSettings) bool {
	return f.Enabled == o.Enabled &&
		f.Delay == o.Delay &&
		f.HideDelay == o.HideDelay &&
		f.Duration == o.Duration &&
		f.Effect.Equal(o.Effect)
}

func (f *FullscreenRevealSettings) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var on bool
		if err := n.Decode(&on); err != nil {
			return &yaml.TypeError{Errors: []string{"fullscreen_reveal must be a bool or mapping"}}
		}
		f.Enabled = on
		return nil
	case yaml.MappingNode:
		var raw struct {
			Enabled   *bool               `yaml:"enabled"`
			Delay     *time.Duration      `yaml:"delay"`
			HideDelay *time.Duration      `yaml:"hide_delay"`
			Duration  *time.Duration      `yaml:"duration"`
			Effect    *RevealEffectConfig `yaml:"effect"`
		}
		if err := n.Decode(&raw); err != nil {
			return err
		}
		if raw.Enabled != nil {
			f.Enabled = *raw.Enabled
		} else {
			f.Enabled = true
		}
		if raw.Delay != nil {
			f.Delay = *raw.Delay
			f.delaySet = true
		}
		if raw.HideDelay != nil {
			f.HideDelay = *raw.HideDelay
			f.hideDelaySet = true
		}
		if raw.Duration != nil {
			f.Duration = *raw.Duration
			f.durationSet = true
		}
		if raw.Effect != nil {
			f.Effect = *raw.Effect
			f.effectSet = true
		} else if ev := subNode(n, "effect"); ev != nil && isNull(ev) {
			f.Effect = RevealEffectConfig{}
			f.effectSet = true
		}
		return nil
	default:
		return &yaml.TypeError{Errors: []string{"fullscreen_reveal must be a bool or mapping"}}
	}
}

func (f *FullscreenRevealSettings) fillDefaults() {
	if !f.delaySet {
		f.Delay = DefaultFullscreenRevealDelay
	}
	if !f.hideDelaySet {
		f.HideDelay = DefaultFullscreenRevealHideDelay
	}
	if !f.durationSet {
		f.Duration = DefaultFullscreenRevealDuration
	}
	if !f.effectSet {
		f.Effect = RevealEffectConfig{Name: DefaultFullscreenRevealEffect}
	}
}

func (f *FullscreenRevealSettings) validate(n *yaml.Node, issues *Issues) {
	if n != nil && n.Kind == yaml.MappingNode {
		checkKeys(n, "bar.fullscreen_reveal", []string{"enabled", "delay", "hide_delay", "duration", "effect"}, issues)
	}
	if f.Delay < 0 {
		issues.add("bar.fullscreen_reveal.delay", n, "cannot be negative, got %v", f.Delay)
	}
	if f.HideDelay < 0 {
		issues.add("bar.fullscreen_reveal.hide_delay", n, "cannot be negative, got %v", f.HideDelay)
	}
	if f.Duration < 0 {
		issues.add("bar.fullscreen_reveal.duration", n, "cannot be negative, got %v", f.Duration)
	}
}

// TextSettings tune the rasterised runs pawbar draws for scripts a terminal
// cell grid cannot express.
type TextSettings struct {
	// BaselineNudge shifts a rasterised run up (negative) or down by this
	// many pixels. Only needed when kitty cannot be asked for its own
	// metrics and the derived baseline lands a pixel out.
	BaselineNudge int `yaml:"baseline_nudge"`
}

// KittySettings decide how many kitty processes pawbar runs.
//
// A kitty process costs a couple of hundred megabytes, and with a bar per
// monitor plus pooled menu panels that adds up fast. `host: own` puts every
// panel in one hidden instance instead, where a panel costs a few megabytes.
type KittySettings struct {
	// Host is "own" (one shared instance, the default) or "none" (a kitty
	// process per panel, how pawbar used to work).
	Host string `yaml:"host"`
	// Config is the kitty.conf the shared instance uses: "inherit" for the
	// user's own (the default), "none" for kitty's built-in defaults, or a
	// path. Only used when Host is "own"; panels in a shared instance
	// cannot have their own config.
	Config string `yaml:"config"`
	// Overrides are extra kitty settings (-o) for the shared instance, on
	// top of the ones pawbar needs.
	Overrides []string `yaml:"overrides"`
	// Command is the kitty binary to run.
	Command string `yaml:"command"`
}

// MenuSettings size the pool of pre-warmed menu panels. A menu opens
// instantly out of the pool and slowly without one, so this trades memory
// for the click.
type MenuSettings struct {
	// Target is how many warm panels one monitor wants: one for the menu,
	// one for the submenu that opens behind it.
	Target int `yaml:"target"`
	// Max caps the whole desktop. Unset spreads a full chain on the
	// monitor the pointer is on and one spare on each of the others; 0
	// turns pooling off and every menu cold starts.
	Max *int `yaml:"max"`

	Opacity     *float64        `yaml:"opacity"`
	Bg          string          `yaml:"bg"`
	Fg          string          `yaml:"fg"`
	HoverBg     string          `yaml:"hover_bg"`
	HoverFg     string          `yaml:"hover_fg"`
	PressBg     string          `yaml:"press_bg"`
	PressFg     string          `yaml:"press_fg"`
	DisabledFg  string          `yaml:"disabled_fg"`
	SeparatorFg string          `yaml:"separator_fg"`
	Padding     MenuPadding     `yaml:"padding"`
	Effects     *module.Effects `yaml:"effects"`
}

func (m *MenuSettings) fillDefaults() {
	if m.Target == 0 {
		m.Target = 2
	}
}

func (m *MenuSettings) validate(n *yaml.Node, issues *Issues) {
	if n != nil && n.Kind == yaml.MappingNode {
		checkKeys(n, "bar.menus", tagsOf(MenuSettings{}), issues)
	}
	if m.Target < 0 {
		issues.add("bar.menus.target", n, "cannot be negative, got %d", m.Target)
	}
	if m.Max != nil && *m.Max < 0 {
		issues.add("bar.menus.max", n, "cannot be negative, got %d", *m.Max)
	}
	if m.Opacity != nil && (*m.Opacity < 0 || *m.Opacity > 1) {
		issues.add("bar.menus.opacity", subNodeOr(n, "opacity", n), "must be between 0 and 1, got %v", *m.Opacity)
	}
	if m.Padding.X < 0 {
		issues.add("bar.menus.padding", subNodeOr(n, "padding", n), "x padding cannot be negative, got %d", m.Padding.X)
	}
	if m.Padding.Y < 0 {
		issues.add("bar.menus.padding", subNodeOr(n, "padding", n), "y padding cannot be negative, got %d", m.Padding.Y)
	}
	for _, cf := range []struct {
		key, val string
	}{
		{"bg", m.Bg},
		{"fg", m.Fg},
		{"hover_bg", m.HoverBg},
		{"hover_fg", m.HoverFg},
		{"press_bg", m.PressBg},
		{"press_fg", m.PressFg},
		{"disabled_fg", m.DisabledFg},
		{"separator_fg", m.SeparatorFg},
	} {
		if cf.val == "" {
			continue
		}
		if _, err := ParseSurfaceColor(cf.val); err != nil {
			issues.add("bar.menus."+cf.key, subNodeOr(n, cf.key, n), "%v", err)
		}
	}
}

// PoolMax is max as the pool wants it: negative for the automatic spread.
func (m MenuSettings) PoolMax() int {
	if m.Max == nil {
		return -1
	}
	return *m.Max
}

// Shared reports whether panels share one kitty process.
func (k KittySettings) Shared() bool { return k.Host == KittyHostOwn }

const (
	KittyHostOwn  = "own"
	KittyHostNone = "none"

	// KittyCmdEnv overrides bar.kitty.command when set.
	KittyCmdEnv = "PAWBAR_KITTY_CMD"
)

func (k *KittySettings) fillDefaults() {
	if k.Host == "" {
		k.Host = KittyHostOwn
	}
	if k.Config == "" {
		k.Config = "inherit"
	}
	if v := os.Getenv(KittyCmdEnv); v != "" {
		k.Command = v
	} else if k.Command == "" {
		k.Command = "kitty"
	}
}

func (k *KittySettings) validate(n *yaml.Node, issues *Issues) {
	switch k.Host {
	case KittyHostOwn, KittyHostNone:
	default:
		issues.add("bar.kitty.host", n,
			`invalid host %q, valid options are: ["own", "none"]`, k.Host)
	}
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
		return k.Config
	}
}

// ResolveEffectsDir returns where user .slang files live: bar.effects_dir
// when set (expanding ~ and resolving relative paths against cfgPath), else
// an effects/ directory beside cfgPath.
func (b BarSettings) ResolveEffectsDir(cfgPath string) string {
	base := filepath.Dir(cfgPath)
	if b.EffectsDir == "" {
		return filepath.Join(base, "effects")
	}
	p := b.EffectsDir
	if p == "~" {
		return os.Getenv("HOME")
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(os.Getenv("HOME"), p[2:])
	}
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

func (b *BarSettings) fillDefaults() {
	if len(b.TruncatePriority) == 0 {
		b.TruncatePriority = []string{"right", "left", "middle"}
	}
	if b.EnableEllipsis == nil {
		t := true
		b.EnableEllipsis = &t
	}
	if b.Ellipsis == "" {
		b.Ellipsis = "…"
	}
	if b.ShrinkMin == 0 {
		b.ShrinkMin = 3
	}
	if b.Edge == "" {
		b.Edge = "top"
	}
	if b.Rows == 0 {
		b.Rows = 1
	}
	if !b.Height.IsSet() && b.Rows > 1 {
		b.Height.Value = b.Rows
	}
	if b.HoverInMs == nil {
		v := DefaultHoverInMs
		b.HoverInMs = &v
	}
	if b.HoverOutMs == nil {
		v := DefaultHoverOutMs
		b.HoverOutMs = &v
	}
	if b.PressMs == nil {
		v := DefaultPressMs
		b.PressMs = &v
	}
	if b.SpringStiffness == nil {
		v := DefaultSpringStiffness
		b.SpringStiffness = &v
	}
	if b.SpringDamping == nil {
		k := *b.SpringStiffness
		if k <= 0 {
			k = DefaultSpringStiffness
		}
		v := 2.0 * math.Sqrt(k)
		b.SpringDamping = &v
	}
	b.Height.fillDefaults()
	b.ExclusiveZone.fillDefaults()
	b.Outputs.fillDefaults()
	b.Kitty.fillDefaults()
	b.Menus.fillDefaults()
	b.FullscreenReveal.fillDefaults()
}

func (b *BarSettings) validate(n *yaml.Node, issues *Issues) {
	switch b.Edge {
	case "top", "bottom", "left", "right":
	default:
		issues.add("bar.edge", subNodeOr(n, "edge", n),
			`invalid edge %q, valid options are: ["top", "bottom", "left", "right"]`, b.Edge)
	}
	b.Margin.validate(subNodeOr(n, "margin", n), issues)
	b.Height.validate(subNodeOr(n, "height", n), issues)
	if b.Rows < 1 || b.Rows > 8 {
		issues.add("bar.rows", subNodeOr(n, "rows", n), "must be between 1 and 8, got %d", b.Rows)
	}
	if b.Opacity != nil && (*b.Opacity < 0 || *b.Opacity > 1) {
		issues.add("bar.opacity", subNodeOr(n, "opacity", n),
			"must be between 0 and 1, got %v", *b.Opacity)
	}
	if b.Bg != "" {
		if _, err := ParseSurfaceColor(b.Bg); err != nil {
			issues.add("bar.bg", subNodeOr(n, "bg", n), "%v", err)
		}
	}
	if b.HoverInMs != nil && *b.HoverInMs < 0 {
		issues.add("bar.hover_in_ms", subNodeOr(n, "hover_in_ms", n), "cannot be negative, got %d", *b.HoverInMs)
	}
	if b.HoverOutMs != nil && *b.HoverOutMs < 0 {
		issues.add("bar.hover_out_ms", subNodeOr(n, "hover_out_ms", n), "cannot be negative, got %d", *b.HoverOutMs)
	}
	if b.PressMs != nil && *b.PressMs < 0 {
		issues.add("bar.press_ms", subNodeOr(n, "press_ms", n), "cannot be negative, got %d", *b.PressMs)
	}
	if b.SpringStiffness != nil && *b.SpringStiffness <= 0 {
		issues.add("bar.spring_stiffness", subNodeOr(n, "spring_stiffness", n), "must be positive, got %v", *b.SpringStiffness)
	}
	if b.SpringDamping != nil && *b.SpringDamping <= 0 {
		issues.add("bar.spring_damping", subNodeOr(n, "spring_damping", n), "must be positive, got %v", *b.SpringDamping)
	}
	if b.Text.BaselineNudge < -64 || b.Text.BaselineNudge > 64 {
		issues.add("bar.text.baseline_nudge", n,
			"must be within a cell, got %d pixels", b.Text.BaselineNudge)
	}
	b.Kitty.validate(subNodeOr(n, "kitty", n), issues)
	b.Menus.validate(subNodeOr(n, "menus", nil), issues)
	b.Outputs.validate(subNodeOr(n, "outputs", n), issues)
	b.FullscreenReveal.validate(subNodeOr(n, "fullscreen_reveal", nil), issues)
	if b.ShrinkMin < 1 {
		issues.add("bar.shrink_min", n, "must be at least 1 column, got %d", b.ShrinkMin)
	}
	if len(b.TruncatePriority) != 3 {
		issues.add("bar.truncate_priority", n,
			"exactly 3 anchors needed, %d provided", len(b.TruncatePriority))
		return
	}
	set := map[string]bool{"left": false, "middle": false, "right": false}
	for _, a := range b.TruncatePriority {
		if _, ok := set[a]; !ok {
			issues.add("bar.truncate_priority", n,
				`invalid anchor %q, valid options are: ["left", "middle", "right"]`, a)
			return
		}
		if set[a] {
			issues.add("bar.truncate_priority", n, "%q listed twice", a)
			return
		}
		set[a] = true
	}
}

// Theme holds user variables and bar-wide defaults.
type Theme struct {
	Vars map[string]string
	// Defaults is the raw `theme.defaults` mapping: Block keys plus an
	// optional `states:` mapping of Blocks. Kept as a node until compile.
	Defaults *yaml.Node
}

// ModuleEntry is one item in a left/middle/right list: a bare name or a
// single-key mapping of name to its options node.
type ModuleEntry struct {
	Name string
	Node *yaml.Node // nil when the entry is a bare name
	Line int
	Col  int
}

var topLevelKeys = []string{"bar", "theme", "left", "middle", "right", "outputs"}

// Load parses config bytes into a File, collecting Issues instead of
// stopping at the first problem. The returned File is usable (with
// defaults) even when issues exist.
func Load(data []byte, path string) (*File, Issues) {
	var issues Issues
	f := &File{Path: path}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		issues.add("", nil, "invalid yaml: %v", err)
		f.Bar.fillDefaults()
		return f, issues
	}
	if len(doc.Content) == 0 { // empty file
		f.Bar.fillDefaults()
		return f, issues
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		issues.add("", root, "top level must be a mapping")
		f.Bar.fillDefaults()
		return f, issues
	}

	// parse theme first so @vars expand in bar and outputs before decoding
	for k, v := range mappingPairs(root) {
		if k.Value == "theme" && !isNull(v) {
			parseTheme(v, &f.Theme, &issues)
		}
	}

	var barNode *yaml.Node
	for k, v := range mappingPairs(root) {
		if isNull(v) { // `left:` with nothing under it is an empty section
			continue
		}
		switch k.Value {
		case "bar":
			barNode = v
			expandVars(barNode, f.Theme.Vars)
			if err := v.Decode(&f.Bar); err != nil {
				issues.add("bar", v, "%s", yamlErr(err))
			}
			checkKeys(v, "bar", tagsOf(BarSettings{}), &issues)
		case "theme":
			// already parsed above
		case "left":
			f.Left = parseEntries(v, "left", &issues)
		case "middle":
			f.Middle = parseEntries(v, "middle", &issues)
		case "right":
			f.Right = parseEntries(v, "right", &issues)
		case "outputs":
			f.Outputs = parseOutputs(v, f.Theme.Vars, &issues)
		default:
			issues.addHint("", k, didYouMean(k.Value, topLevelKeys),
				"unknown key %q", k.Value)
		}
	}

	f.Bar.fillDefaults()
	f.Bar.validate(barNode, &issues)

	// Substitute @vars everywhere they can appear. A per-output section
	// sees the base vars plus its own.
	expandFileVars(f, f.Theme.Vars)
	for _, name := range f.OutputNames() {
		o := f.Outputs[name]
		vars := f.Theme.Vars
		if len(o.Theme.Vars) > 0 {
			vars = make(map[string]string, len(f.Theme.Vars)+len(o.Theme.Vars))
			maps.Copy(vars, f.Theme.Vars)
			maps.Copy(vars, o.Theme.Vars)
		}
		if len(vars) > 0 {
			expandVars(o.Theme.Defaults, vars)
			for _, side := range [][]ModuleEntry{o.Left, o.Middle, o.Right} {
				for _, e := range side {
					expandVars(e.Node, vars)
				}
			}
		}
		if !f.Bar.Outputs.Matches(name) {
			issues.add("outputs."+name, o.Key,
				"not selected by bar.outputs (%s), so this section is never used", f.Bar.Outputs)
		}
		// Settings only make sense merged: a base `truncate_priority`
		// plus an override's must still name all three anchors.
		if o.Bar != nil {
			merged := f.For(name)
			merged.Bar.validate(o.Bar, &issues)
		}
	}
	return f, issues
}

// expandFileVars substitutes @vars in the root document's theme defaults
// and module entries.
func expandFileVars(f *File, vars map[string]string) {
	if len(vars) == 0 {
		return
	}
	expandVars(f.Theme.Defaults, vars)
	for _, side := range [][]ModuleEntry{f.Left, f.Middle, f.Right} {
		for _, e := range side {
			expandVars(e.Node, vars)
		}
	}
}

// Read loads and parses the config file at path.
func Read(path string) (*File, Issues) {
	data, err := os.ReadFile(path)
	if err != nil {
		var issues Issues
		issues.add("", nil, "cannot read config: %v", err)
		f := &File{Path: path}
		f.Bar.fillDefaults()
		return f, issues
	}
	return Load(data, path)
}

func parseTheme(n *yaml.Node, t *Theme, issues *Issues) {
	if n.Kind != yaml.MappingNode {
		issues.add("theme", n, "theme must be a mapping")
		return
	}
	for k, v := range mappingPairs(n) {
		if isNull(v) {
			continue
		}
		switch k.Value {
		case "vars":
			if err := v.Decode(&t.Vars); err != nil {
				issues.add("theme.vars", v, "%s", yamlErr(err))
			}
		case "defaults":
			t.Defaults = v
		default:
			issues.addHint("theme", k, didYouMean(k.Value, []string{"vars", "defaults"}),
				"unknown key %q", k.Value)
		}
	}
}

func parseEntries(n *yaml.Node, side string, issues *Issues) []ModuleEntry {
	if n.Kind != yaml.SequenceNode {
		issues.add(side, n, "%s must be a list of modules", side)
		return nil
	}
	out := make([]ModuleEntry, 0, len(n.Content))
	for i, item := range n.Content {
		path := fmt.Sprintf("%s[%d]", side, i)
		switch item.Kind {
		case yaml.ScalarNode:
			out = append(out, ModuleEntry{Name: item.Value, Line: item.Line, Col: item.Column})
		case yaml.MappingNode:
			if len(item.Content) != 2 {
				issues.add(path, item,
					"a module entry must be a bare name or a single `name: {options}` mapping")
				continue
			}
			key, val := item.Content[0], item.Content[1]
			e := ModuleEntry{Name: key.Value, Line: key.Line, Col: key.Column}
			switch {
			case isNull(val): // `- clock:` with nothing under it
			case val.Kind == yaml.ScalarNode:
				e.Node = formatShorthand(val)
			default:
				e.Node = val
			}
			out = append(out, e)
		default:
			issues.add(path, item, "invalid module entry")
		}
	}
	return out
}

// formatShorthand expands a scalar entry value into a one-key options
// mapping: `- gap: " │ "` means `- gap: {format: " │ "}`. Format is the only
// key a scalar entry could plausibly mean, and it keeps a bar's punctuation
// (gaps, dividers) on one line each.
func formatShorthand(v *yaml.Node) *yaml.Node {
	key := &yaml.Node{
		Kind:   yaml.ScalarNode,
		Tag:    "!!str",
		Value:  "format",
		Line:   v.Line,
		Column: v.Column,
	}
	return &yaml.Node{
		Kind:    yaml.MappingNode,
		Tag:     "!!map",
		Content: []*yaml.Node{key, v},
		Line:    v.Line,
		Column:  v.Column,
	}
}

// expandVars replaces scalar values of the form "@name" with the value of
// theme.vars.name, recursively. Unmatched @refs are left for downstream
// parsing (built-in color names like @urgent live there).
func expandVars(n *yaml.Node, vars map[string]string) {
	if n == nil {
		return
	}
	if n.Kind == yaml.ScalarNode && strings.HasPrefix(n.Value, "@") {
		if v, ok := vars[strings.TrimPrefix(n.Value, "@")]; ok {
			n.Value = v
			n.Tag = "!!str"
		}
		return
	}
	for _, c := range n.Content {
		expandVars(c, vars)
	}
}

// mappingPairs iterates a mapping node's key/value node pairs.
func mappingPairs(n *yaml.Node) func(yield func(*yaml.Node, *yaml.Node) bool) {
	return func(yield func(*yaml.Node, *yaml.Node) bool) {
		if n == nil || n.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if !yield(n.Content[i], n.Content[i+1]) {
				return
			}
		}
	}
}

// isNull reports whether a node is yaml null (an empty section).
func isNull(n *yaml.Node) bool {
	return n == nil || (n.Kind == yaml.ScalarNode && n.Tag == "!!null")
}

// yamlErr strips yaml.v3's "yaml: " prefix so issues read cleanly.
func yamlErr(err error) string {
	return strings.TrimPrefix(err.Error(), "yaml: ")
}
