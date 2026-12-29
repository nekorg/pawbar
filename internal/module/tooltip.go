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

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
	"go.rockorager.dev/vaxis"
)

const (
	DefaultTooltipDelay    = 250 * time.Millisecond
	DefaultTooltipMaxWidth = 48
)

// DefaultTooltipPadding is a cell either side of the text.
var DefaultTooltipPadding = Box{Left: Length{Value: 1}, Right: Length{Value: 1}}

// TooltipSpec configures a floating hover tooltip on a module block or group.
type TooltipSpec struct {
	Format   *Format   `yaml:"format"`
	Delay    *Duration `yaml:"delay"`
	MaxWidth *int      `yaml:"max_width"`
	Padding  *Box      `yaml:"padding"`
	Fg       *Color    `yaml:"fg"`
	Bg       *Color    `yaml:"bg"`
	Opacity  *float64  `yaml:"opacity"`
	Effects  *Effects  `yaml:"effects"`
	Clear    bool      `yaml:"-"`
}

// Formatter returns the tooltip's format, or nil.
func (t *TooltipSpec) Formatter() Formatter {
	if t == nil {
		return nil
	}
	if t.Format != nil {
		return t.Format
	}
	return nil
}

// UnmarshalYAML accepts a shorthand format string, false/null to clear, or a mapping.
func (t *TooltipSpec) UnmarshalYAML(n ast.Node) error {
	if yamlx.IsScalar(n) {
		if yamlx.IsNull(n) || (yamlx.IsBool(n) && yamlx.Text(n) == "false") {
			*t = TooltipSpec{Clear: true}
			return nil
		}
		if !yamlx.IsString(n) {
			return fmt.Errorf("tooltip must be a format string, false, or mapping")
		}
		if yamlx.Text(n) == "" {
			*t = TooltipSpec{Clear: true}
			return nil
		}
		f, err := CompileFormat(yamlx.Text(n))
		if err != nil {
			return err
		}
		*t = TooltipSpec{Format: f}
		return nil
	}
	if !yamlx.IsMap(n) {
		return fmt.Errorf("tooltip must be a format string, false, or mapping")
	}
	type rawTooltip struct {
		Format   *Format   `yaml:"format"`
		Delay    *Duration `yaml:"delay"`
		MaxWidth *int      `yaml:"max_width"`
		Padding  *Box      `yaml:"padding"`
		Fg       *Color    `yaml:"fg"`
		Bg       *Color    `yaml:"bg"`
		Opacity  *float64  `yaml:"opacity"`
		Effects  *Effects  `yaml:"effects"`
	}
	var raw rawTooltip
	if err := yamlx.Decode(n, &raw); err != nil {
		return err
	}
	for k, v := range yamlx.Pairs(n) {
		if yamlx.Text(k) == "effects" && yamlx.IsScalar(v) && yamlx.IsNull(v) {
			raw.Effects = &Effects{Clear: true}
		}
		switch yamlx.Text(k) {
		case "format", "delay", "max_width", "padding", "fg", "bg", "opacity", "effects":
		default:
			return fmt.Errorf("tooltip: unknown key %q", yamlx.Text(k))
		}
	}
	if raw.Delay != nil && raw.Delay.Go() < 0 {
		return fmt.Errorf("tooltip.delay cannot be negative")
	}
	if raw.MaxWidth != nil && *raw.MaxWidth < 1 {
		return fmt.Errorf("tooltip.max_width must be at least 1, got %d", *raw.MaxWidth)
	}
	if raw.Padding != nil && raw.Padding.Negative() {
		return fmt.Errorf("tooltip.padding cannot be negative")
	}
	if raw.Opacity != nil && (*raw.Opacity < 0 || *raw.Opacity > 1) {
		return fmt.Errorf("tooltip.opacity must be between 0 and 1, got %v", *raw.Opacity)
	}
	*t = TooltipSpec{
		Format:   raw.Format,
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
	Padding    Box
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
		a.Padding != b.Padding ||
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
		Padding:  DefaultTooltipPadding,
		Effects:  spec.Effects,
	}
	if spec.Delay != nil {
		out.Delay = spec.Delay.Go()
	}
	if spec.MaxWidth != nil {
		out.MaxWidth = *spec.MaxWidth
	}
	if spec.Padding != nil {
		out.Padding = *spec.Padding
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
