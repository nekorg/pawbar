// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"go.rockorager.dev/vaxis"
	"gopkg.in/yaml.v3"
)

const (
	DefaultTooltipDelay    = 250 * time.Millisecond
	DefaultTooltipMaxWidth = 48
	DefaultTooltipPadX     = 1
	DefaultTooltipPadY     = 0
)

// TooltipPadding holds inner cell padding for a floating tooltip panel.
type TooltipPadding struct {
	X int
	Y int
}

// UnmarshalYAML accepts a single int, [y, x], or {x, y}.
func (p *TooltipPadding) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var v int
		if err := n.Decode(&v); err != nil {
			return err
		}
		if v < 0 {
			return fmt.Errorf("tooltip padding cannot be negative, got %d", v)
		}
		p.X, p.Y = v, v
		return nil
	case yaml.SequenceNode:
		var vals []int
		if err := n.Decode(&vals); err != nil {
			return err
		}
		if len(vals) != 2 {
			return fmt.Errorf("tooltip padding list must have 2 elements [y, x], got %d", len(vals))
		}
		if vals[0] < 0 || vals[1] < 0 {
			return fmt.Errorf("tooltip padding cannot be negative")
		}
		p.Y, p.X = vals[0], vals[1]
		return nil
	case yaml.MappingNode:
		var m struct {
			X int `yaml:"x"`
			Y int `yaml:"y"`
		}
		if err := n.Decode(&m); err != nil {
			return err
		}
		if m.X < 0 || m.Y < 0 {
			return fmt.Errorf("tooltip padding cannot be negative")
		}
		p.X, p.Y = m.X, m.Y
		return nil
	default:
		return fmt.Errorf("tooltip padding must be an integer, [y, x], or {x, y}")
	}
}

// TooltipSpec configures a floating hover tooltip on a module block or group.
type TooltipSpec struct {
	Format   *Format         `yaml:"format"`
	Template *Template       `yaml:"template"`
	Delay    *Duration       `yaml:"delay"`
	MaxWidth *int            `yaml:"max_width"`
	Padding  *TooltipPadding `yaml:"padding"`
	Fg       *Color          `yaml:"fg"`
	Bg       *Color          `yaml:"bg"`
	Opacity  *float64        `yaml:"opacity"`
	Effects  *Effects        `yaml:"effects"`
	Clear    bool            `yaml:"-"`
}

// Formatter returns the tooltip's active formatter, Template winning over Format.
func (t *TooltipSpec) Formatter() Formatter {
	if t == nil {
		return nil
	}
	if t.Template != nil {
		return t.Template
	}
	if t.Format != nil {
		return t.Format
	}
	return nil
}

// UnmarshalYAML accepts a shorthand format string, false/null to clear, or a mapping.
func (t *TooltipSpec) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		if n.Tag == "!!null" || (n.Tag == "!!bool" && n.Value == "false") {
			*t = TooltipSpec{Clear: true}
			return nil
		}
		if n.Tag != "!!str" {
			return fmt.Errorf("tooltip must be a format string, false, or mapping")
		}
		if n.Value == "" {
			*t = TooltipSpec{Clear: true}
			return nil
		}
		f, err := CompileFormat(n.Value)
		if err != nil {
			return err
		}
		*t = TooltipSpec{Format: f}
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("tooltip must be a format string, false, or mapping")
	}
	type rawTooltip struct {
		Format   *Format         `yaml:"format"`
		Template *Template       `yaml:"template"`
		Delay    *Duration       `yaml:"delay"`
		MaxWidth *int            `yaml:"max_width"`
		Padding  *TooltipPadding `yaml:"padding"`
		Fg       *Color          `yaml:"fg"`
		Bg       *Color          `yaml:"bg"`
		Opacity  *float64        `yaml:"opacity"`
		Effects  *Effects        `yaml:"effects"`
	}
	var raw rawTooltip
	if err := n.Decode(&raw); err != nil {
		return err
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Value == "effects" && v.Kind == yaml.ScalarNode && v.Tag == "!!null" {
			raw.Effects = &Effects{Clear: true}
		}
		switch k.Value {
		case "format", "template", "delay", "max_width", "padding", "fg", "bg", "opacity", "effects":
		default:
			return fmt.Errorf("tooltip: unknown key %q", k.Value)
		}
	}
	if raw.Delay != nil && raw.Delay.Go() < 0 {
		return fmt.Errorf("tooltip.delay cannot be negative")
	}
	if raw.MaxWidth != nil && *raw.MaxWidth < 1 {
		return fmt.Errorf("tooltip.max_width must be at least 1, got %d", *raw.MaxWidth)
	}
	if raw.Opacity != nil && (*raw.Opacity < 0 || *raw.Opacity > 1) {
		return fmt.Errorf("tooltip.opacity must be between 0 and 1, got %v", *raw.Opacity)
	}
	*t = TooltipSpec{
		Format:   raw.Format,
		Template: raw.Template,
		Delay:    raw.Delay,
		MaxWidth: raw.MaxWidth,
		Padding:  raw.Padding,
		Fg:       raw.Fg,
		Bg:       raw.Bg,
		Opacity:  raw.Opacity,
		Effects:  raw.Effects,
	}
	return nil
}

// TooltipSpan is one styled run on a tooltip line. Fg/Bg encode vaxis.Color directly.
type TooltipSpan struct {
	Text      string
	Fg        uint32
	Bg        uint32
	Attr      uint8
	Underline bool
}

// TooltipContent is the rendered, style-resolved payload carried on a segment or group.
type TooltipContent struct {
	Lines      [][]TooltipSpan
	Delay      time.Duration
	MaxWidth   int
	PadX, PadY int
	HasFg      bool
	Fg         uint32
	HasBg      bool
	Bg         uint32
	HasOpacity bool
	Opacity    float64
	Effects    *Effects
}

// Empty reports whether the tooltip has no visible text.
func (c *TooltipContent) Empty() bool {
	if c == nil || len(c.Lines) == 0 {
		return true
	}
	for _, line := range c.Lines {
		for _, sp := range line {
			if sp.Text != "" {
				return false
			}
		}
	}
	return true
}

// Equal reports whether a and b render identically.
func (a *TooltipContent) Equal(b *TooltipContent) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Delay != b.Delay || a.MaxWidth != b.MaxWidth ||
		a.PadX != b.PadX || a.PadY != b.PadY ||
		a.HasFg != b.HasFg || a.Fg != b.Fg ||
		a.HasBg != b.HasBg || a.Bg != b.Bg ||
		a.HasOpacity != b.HasOpacity || a.Opacity != b.Opacity ||
		!sameEffectsBlock(a.Effects, b.Effects) {
		return false
	}
	return slices.EqualFunc(a.Lines, b.Lines, func(x, y []TooltipSpan) bool {
		return slices.Equal(x, y)
	})
}

func sameEffectsBlock(a, b *Effects) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Clear != b.Clear || !slices.Equal(a.Order, b.Order) || len(a.Items) != len(b.Items) {
		return false
	}
	for k, v := range a.Items {
		ov, ok := b.Items[k]
		if !ok || !sameEffectSpec(&v, &ov) {
			return false
		}
	}
	return true
}

func colorToRGB24(c vaxis.Color) (uint32, bool) {
	p := c.Params()
	if len(p) != 3 {
		return 0, false
	}
	return uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2]), true
}

// RenderTooltip evaluates spec against data and resolves inline styles with vars.
func RenderTooltip(spec *TooltipSpec, data P, vars map[string]string) (*TooltipContent, error) {
	if spec == nil || spec.Clear {
		return nil, nil
	}
	f := spec.Formatter()
	if f == nil {
		return nil, nil
	}
	parts, err := f.RenderParts(0, data)
	if err != nil {
		return nil, err
	}
	lines := [][]TooltipSpan{{}}
	for _, p := range parts {
		st := p.Style.Apply(vaxis.Style{}, vars)
		segs := strings.Split(p.Text, "\n")
		for i, seg := range segs {
			if i > 0 {
				lines = append(lines, nil)
			}
			if seg == "" {
				continue
			}
			lines[len(lines)-1] = append(lines[len(lines)-1], TooltipSpan{
				Text:      seg,
				Fg:        uint32(st.Foreground),
				Bg:        uint32(st.Background),
				Attr:      uint8(st.Attribute),
				Underline: st.UnderlineStyle != vaxis.UnderlineOff,
			})
		}
	}
	out := &TooltipContent{
		Lines:    lines,
		Delay:    DefaultTooltipDelay,
		MaxWidth: DefaultTooltipMaxWidth,
		PadX:     DefaultTooltipPadX,
		PadY:     DefaultTooltipPadY,
		Effects:  spec.Effects,
	}
	if spec.Delay != nil {
		out.Delay = spec.Delay.Go()
	}
	if spec.MaxWidth != nil {
		out.MaxWidth = *spec.MaxWidth
	}
	if spec.Padding != nil {
		out.PadX, out.PadY = spec.Padding.X, spec.Padding.Y
	}
	if spec.Fg != nil {
		if rgb, ok := colorToRGB24(spec.Fg.Go()); ok {
			out.HasFg, out.Fg = true, rgb
		}
	}
	if spec.Bg != nil {
		if rgb, ok := colorToRGB24(spec.Bg.Go()); ok {
			out.HasBg, out.Bg = true, rgb
		}
	}
	if spec.Opacity != nil {
		out.HasOpacity, out.Opacity = true, *spec.Opacity
	}
	if out.Empty() {
		return nil, nil
	}
	return out, nil
}
