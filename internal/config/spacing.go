// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
	"github.com/nekorg/pawbar/pkg/module"
)

// SeparatorSpec is a divider drawn between a container's children: text,
// or a mapping of format, style keys and padding. It has no data behind it,
// so no placeholders.
type SeparatorSpec struct {
	Block module.Block
}

// separatorKeys are the block keys a separator mapping takes.
var separatorKeys = []string{"format", "fg", "bg", "bold", "dim", "italic", "underline", "blink", "reverse", "strikethrough", "padding"}

// TextSeparator is a plain separator of s, mostly for tests.
func TextSeparator(s string) SeparatorSpec {
	return SeparatorSpec{Block: module.Block{Format: module.MustFormat(s)}}
}

// Empty reports whether the separator draws nothing.
func (s SeparatorSpec) Empty() bool {
	return s.Block.Format == nil || s.Block.Format.String() == ""
}

func (s *SeparatorSpec) UnmarshalYAML(n ast.Node) error {
	*s = SeparatorSpec{}
	switch {
	case yamlx.IsNull(n):
		return nil
	case yamlx.IsScalar(n):
		f, err := module.CompileFormat(yamlx.Text(n))
		if err != nil {
			return err
		}
		s.Block.Format = f
	case yamlx.IsMap(n):
		for k := range yamlx.Pairs(n) {
			if !contains(separatorKeys, yamlx.Text(k)) {
				msg := fmt.Sprintf("unknown key %q", yamlx.Text(k))
				if hint := didYouMean(yamlx.Text(k), separatorKeys); hint != "" {
					msg += ", " + hint
				}
				return fmt.Errorf("%s; a separator takes a format, style keys and padding", msg)
			}
		}
		if err := yamlx.Decode(n, &s.Block); err != nil {
			return err
		}
		if s.Block.Padding != nil && s.Block.Padding.Negative() {
			return errors.New("separator padding cannot be negative")
		}
	default:
		return errors.New("a separator must be text or a mapping of format, style keys and padding")
	}
	if s.Block.Format != nil && len(s.Block.Format.Placeholders()) > 0 {
		return fmt.Errorf("a separator has no placeholders, got %v", s.Block.Format.Placeholders())
	}
	return nil
}

type SepPiece = module.SepPiece

// Spacing is how a container spaces its children. nil fields are unset and
// take the enclosing container's.
type Spacing struct {
	Gap       *Gap           `yaml:"gap"`
	Separator *SeparatorSpec `yaml:"separator"`
	GapHit    *GapHit        `yaml:"gap_hit"`
}

// Gap is empty room between children.
type Gap struct{ module.Length }

func (g *Gap) UnmarshalYAML(n ast.Node) error {
	l, err := decodeGap(n)
	if err != nil {
		return err
	}
	g.Length = l
	return nil
}

// GapHit is the share of a join, 0 to 1, that clicks hand to the two
// neighbours, split from each edge.
type GapHit float64

func (h *GapHit) UnmarshalYAML(n ast.Node) error {
	var v float64
	if err := yamlx.Decode(n, &v); err != nil || v < 0 || v > 1 {
		return fmt.Errorf("gap_hit must be a number from 0 to 1, got %s", yamlx.Text(n))
	}
	*h = GapHit(v)
	return nil
}

// spacingKeys are the yaml keys of Spacing.
var spacingKeys = []string{"gap", "separator", "gap_hit"}

// Over returns s on top of base, key by key.
func (s Spacing) Over(base Spacing) Spacing {
	out := base
	if s.Gap != nil {
		out.Gap = s.Gap
	}
	if s.Separator != nil {
		out.Separator = s.Separator
	}
	if s.GapHit != nil {
		out.GapHit = s.GapHit
	}
	return out
}

// DefaultGapHit hands a whole join to the two neighbours.
const DefaultGapHit = 1.0

type Join = module.Join

// Resolve renders s over base, the style a separator inherits.
func (s Spacing) Resolve(base module.Block, vars map[string]string) Join {
	j := Join{GapHit: DefaultGapHit}
	if s.Gap != nil {
		j.Gap = s.Gap.Length
	}
	if s.GapHit != nil {
		j.GapHit = float64(*s.GapHit)
	}
	if s.Separator == nil || s.Separator.Empty() {
		return j
	}
	blk := s.Separator.Block.Over(base)
	style := blk.Style()
	parts, _ := s.Separator.Block.Format.RenderParts(0, nil)
	for _, p := range parts {
		j.Sep = append(j.Sep, SepPiece{Text: p.Text, Style: p.Style.Apply(style, vars)})
	}
	j.SepPad = s.Separator.Block.Pad()
	j.PadStyle = style
	return j
}

// decodeSpacing reads gap, separator and gap_hit off a container mapping.
func decodeSpacing(n ast.Node, path string, issues *Issues) Spacing {
	var s Spacing
	if n == nil || !yamlx.IsMap(n) {
		return s
	}
	if gn := yamlx.Sub(n, "gap"); gn != nil {
		var g Gap
		if err := yamlx.Decode(gn, &g); err != nil {
			issues.add(path+".gap", gn, "%s", yamlErr(err))
		} else {
			s.Gap = &g
		}
	}
	if sn := yamlx.Sub(n, "separator"); sn != nil {
		var sep SeparatorSpec
		if err := yamlx.Decode(sn, &sep); err != nil {
			issues.add(path+".separator", sn, "%s", yamlErr(err))
		} else {
			s.Separator = &sep
		}
	}
	if hn := yamlx.Sub(n, "gap_hit"); hn != nil {
		var h GapHit
		if err := yamlx.Decode(hn, &h); err != nil {
			issues.add(path+".gap_hit", hn, "%s", yamlErr(err))
		} else {
			s.GapHit = &h
		}
	}
	return s
}

// decodeGap reads a gap length, pointing text gaps at separator.
func decodeGap(n ast.Node) (module.Length, error) {
	var l module.Length
	if err := yamlx.Decode(n, &l); err != nil {
		if yamlx.IsMap(n) {
			return l, errors.New("gap takes a length. move the divider mapping to `separator`")
		}
		if yamlx.IsScalar(n) && !yamlx.IsInt(n) {
			return l, fmt.Errorf("gap is empty room now: cells (1) or pixels (\"6px\"), got %q; a divider goes in `separator`", yamlx.Text(n))
		}
		return l, err
	}
	return l, nil
}

// decodeJoin reads a `join` entry's value: a number or length is a gap,
// other text a separator, a mapping any of gap, separator and gap_hit.
func decodeJoin(n ast.Node, path string, issues *Issues) Spacing {
	switch {
	case n == nil || yamlx.IsNull(n):
		return Spacing{}
	case yamlx.IsMap(n):
		for k := range yamlx.Pairs(n) {
			if !contains(spacingKeys, yamlx.Text(k)) {
				issues.addHint(path, k, didYouMean(yamlx.Text(k), spacingKeys),
					"unknown key %q; a join takes gap, separator and gap_hit", yamlx.Text(k))
			}
		}
		return decodeSpacing(n, path, issues)
	case yamlx.IsScalar(n):
		if yamlx.IsInt(n) {
			if l, err := decodeGap(n); err == nil {
				return Spacing{Gap: &Gap{l}}
			}
		} else if l, err := module.ParseLength(yamlx.Text(n)); err == nil {
			return Spacing{Gap: &Gap{l}}
		}
		var sep SeparatorSpec
		if err := yamlx.Decode(n, &sep); err != nil {
			issues.add(path, n, "%s", yamlErr(err))
			return Spacing{}
		}
		return Spacing{Separator: &sep}
	default:
		issues.add(path, n, "a join is a gap (1, \"6px\"), separator text, or {gap, separator, gap_hit}")
		return Spacing{}
	}
}
