// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
	"go.rockorager.dev/vaxis"
)

// TextSize wraps vaxis.TextSize for YAML config (OSC 66 text sizing).
type TextSize vaxis.TextSize

func (t TextSize) Go() vaxis.TextSize { return vaxis.TextSize(t) }

// UnmarshalYAML accepts shorthand strings ("3/4", "scale:2", "2x") or a mapping
// ({scale, width, fraction, valign, halign}).
func (t *TextSize) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) {
			*t = 0
			return nil
		}
		if yamlx.IsInt(n) {
			s, err := strconv.Atoi(yamlx.Text(n))
			if err != nil || s < 1 || s > vaxis.MaxTextScale {
				return fmt.Errorf("text_size scale must be 1..%d, got %q", vaxis.MaxTextScale, yamlx.Text(n))
			}
			*t = TextSize(vaxis.Scaled(s, 0))
			return nil
		}
		if !yamlx.IsString(n) {
			return fmt.Errorf("text_size must be a string, integer scale, or mapping")
		}
		ts, err := ParseTextSizeString(yamlx.Text(n))
		if err != nil {
			return err
		}
		*t = TextSize(ts)
		return nil
	case yamlx.Map:
		var raw struct {
			Scale    int    `yaml:"scale"`
			Width    int    `yaml:"width"`
			Fraction string `yaml:"fraction"`
			VAlign   string `yaml:"valign"`
			HAlign   string `yaml:"halign"`
		}
		if err := yamlx.Decode(n, &raw); err != nil {
			return err
		}
		for key := range yamlx.Pairs(n) {
			switch yamlx.KeyText(key) {
			case "scale", "width", "fraction", "valign", "halign":
			default:
				return fmt.Errorf("text_size: unknown key %q", yamlx.KeyText(key))
			}
		}
		scale := raw.Scale
		if scale == 0 {
			scale = 1
		}
		if scale < 1 || scale > vaxis.MaxTextScale {
			return fmt.Errorf("text_size.scale must be 1..%d, got %d", vaxis.MaxTextScale, scale)
		}
		if raw.Width < 0 || raw.Width > vaxis.MaxTextWidth {
			return fmt.Errorf("text_size.width must be 0..%d, got %d", vaxis.MaxTextWidth, raw.Width)
		}
		ts := vaxis.Scaled(scale, raw.Width)
		if raw.Fraction != "" {
			num, den, err := parseFraction(raw.Fraction)
			if err != nil {
				return fmt.Errorf("text_size.fraction: %w", err)
			}
			ts = ts.Fraction(num, den)
		}
		va, ha := vaxis.VAlignTop, vaxis.HAlignLeft
		if raw.VAlign != "" {
			v, err := parseTextVAlign(raw.VAlign)
			if err != nil {
				return fmt.Errorf("text_size.valign: %w", err)
			}
			va = v
		}
		if raw.HAlign != "" {
			h, err := parseTextHAlign(raw.HAlign)
			if err != nil {
				return fmt.Errorf("text_size.halign: %w", err)
			}
			ha = h
		}
		if raw.VAlign != "" || raw.HAlign != "" {
			ts = ts.Align(va, ha)
		}
		*t = TextSize(ts)
		return nil
	default:
		return fmt.Errorf("text_size must be a string, integer scale, or mapping")
	}
}

// ParseTextSizeString parses shorthand OSC 66 sizing strings like "3/4", "scale:2", "2x",
// or space-separated tokens like "3/4 valign:center".
func ParseTextSizeString(s string) (vaxis.TextSize, error) {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) == 0 {
		return 0, nil
	}
	scale := 1
	width := 0
	num, den := 0, 0
	va := vaxis.VAlignTop
	ha := vaxis.HAlignLeft
	hasAlign := false

	for _, tok := range fields {
		low := strings.ToLower(tok)
		switch {
		case strings.HasPrefix(low, "scale:"):
			v, err := strconv.Atoi(low[6:])
			if err != nil || v < 1 || v > vaxis.MaxTextScale {
				return 0, fmt.Errorf("invalid scale %q (must be 1..%d)", tok, vaxis.MaxTextScale)
			}
			scale = v
		case strings.HasPrefix(low, "size:"):
			n, d, err := parseFraction(low[5:])
			if err != nil {
				return 0, err
			}
			num, den = n, d
		case strings.HasPrefix(low, "width:"):
			v, err := strconv.Atoi(low[6:])
			if err != nil || v < 0 || v > vaxis.MaxTextWidth {
				return 0, fmt.Errorf("invalid width %q (must be 0..%d)", tok, vaxis.MaxTextWidth)
			}
			width = v
		case strings.HasPrefix(low, "valign:"):
			v, err := parseTextVAlign(low[7:])
			if err != nil {
				return 0, err
			}
			va, hasAlign = v, true
		case strings.HasPrefix(low, "halign:"):
			h, err := parseTextHAlign(low[7:])
			if err != nil {
				return 0, err
			}
			ha, hasAlign = h, true
		case strings.Contains(low, "/"):
			n, d, err := parseFraction(low)
			if err != nil {
				return 0, err
			}
			num, den = n, d
		case strings.HasSuffix(low, "x") && len(low) > 1:
			v, err := strconv.Atoi(low[:len(low)-1])
			if err != nil || v < 1 || v > vaxis.MaxTextScale {
				return 0, fmt.Errorf("invalid scale %q", tok)
			}
			scale = v
		default:
			return 0, fmt.Errorf("invalid text_size token %q", tok)
		}
	}
	ts := vaxis.Scaled(scale, width)
	if num > 0 && den > num {
		ts = ts.Fraction(num, den)
	}
	if hasAlign {
		ts = ts.Align(va, ha)
	}
	return ts, nil
}

func parseFraction(s string) (int, int, error) {
	a, b, ok := strings.Cut(s, "/")
	if !ok {
		return 0, 0, fmt.Errorf("expected num/den fraction, got %q", s)
	}
	num, err1 := strconv.Atoi(a)
	den, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || num <= 0 || den <= num || den > 15 {
		return 0, 0, fmt.Errorf("invalid fraction %q (need 0 < num < den <= 15)", s)
	}
	return num, den, nil
}

func parseTextVAlign(s string) (vaxis.VerticalAlign, error) {
	switch strings.ToLower(s) {
	case "top":
		return vaxis.VAlignTop, nil
	case "bottom":
		return vaxis.VAlignBottom, nil
	case "center", "centre", "middle":
		return vaxis.VAlignCentre, nil
	default:
		return vaxis.VAlignTop, fmt.Errorf("invalid valign %q (valid: top, center, bottom)", s)
	}
}

func parseTextHAlign(s string) (vaxis.HorizontalAlign, error) {
	switch strings.ToLower(s) {
	case "left":
		return vaxis.HAlignLeft, nil
	case "right":
		return vaxis.HAlignRight, nil
	case "center", "centre", "middle":
		return vaxis.HAlignCentre, nil
	default:
		return vaxis.HAlignLeft, fmt.Errorf("invalid halign %q (valid: left, center, right)", s)
	}
}

// VAlign controls how a single-row module aligns inside a multi-row bar.
type VAlign uint8

const (
	VAlignAuto VAlign = iota
	VAlignTop
	VAlignCenter
	VAlignBottom
	VAlignScale
)

func (v *VAlign) UnmarshalYAML(n ast.Node) error {
	if yamlx.IsScalar(n) && yamlx.IsNull(n) {
		*v = VAlignAuto
		return nil
	}
	var s string
	if err := yamlx.Decode(n, &s); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		*v = VAlignAuto
	case "top":
		*v = VAlignTop
	case "center", "centre", "middle":
		*v = VAlignCenter
	case "bottom":
		*v = VAlignBottom
	case "scale":
		*v = VAlignScale
	default:
		return fmt.Errorf(`invalid valign %q, valid options are: ["top", "center", "bottom", "scale"]`, s)
	}
	return nil
}

// FontSpec configures opt-in custom or proportional HarfBuzz font shaping on a
// bar, group, or module.
type FontSpec struct {
	Family       string  `yaml:"family"`
	Size         float64 `yaml:"size"`
	Weight       int     `yaml:"weight"`
	Proportional bool    `yaml:"proportional"`
}

// Active reports whether this font spec requests HarfBuzz rasterization instead
// of kitty's default terminal cell font.
func (f *FontSpec) Active() bool {
	if f == nil {
		return false
	}
	return f.Proportional || f.Family != "" || f.Size > 0 || f.Weight > 0
}

// Equal compares two optional FontSpecs by value.
func (f *FontSpec) Equal(o *FontSpec) bool {
	if f == o {
		return true
	}
	if f == nil || o == nil {
		return false
	}
	return *f == *o
}

// UnmarshalYAML accepts a bare font family string or a mapping.
func (f *FontSpec) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) {
			*f = FontSpec{}
			return nil
		}
		var fam string
		if err := yamlx.Decode(n, &fam); err != nil {
			return err
		}
		*f = FontSpec{Family: strings.TrimSpace(fam)}
		return nil
	case yamlx.Map:
		type rawFont struct {
			Family       string  `yaml:"family"`
			Size         float64 `yaml:"size"`
			Weight       int     `yaml:"weight"`
			Proportional bool    `yaml:"proportional"`
		}
		var raw rawFont
		if err := yamlx.Decode(n, &raw); err != nil {
			return err
		}
		for key := range yamlx.Pairs(n) {
			switch yamlx.KeyText(key) {
			case "family", "size", "weight", "proportional":
			default:
				return fmt.Errorf("font: unknown key %q", yamlx.KeyText(key))
			}
		}
		if raw.Size < 0 {
			return fmt.Errorf("font.size cannot be negative, got %v", raw.Size)
		}
		if raw.Weight < 0 || raw.Weight > 1000 {
			return fmt.Errorf("font.weight must be 0..1000, got %d", raw.Weight)
		}
		*f = FontSpec(raw)
		return nil
	default:
		return fmt.Errorf("font must be a family name or mapping")
	}
}
