// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package config

import (
	"fmt"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
	"github.com/nekorg/pawbar/pkg/module"
	"go.rockorager.dev/vaxis"
)

// GapSpec is a gap that is not a module of its own: bar.layout.gap and a
// group's gap. It takes the same forms as a `gap` entry, a string being its
// format and a mapping a block, minus everything that would need a module
// behind it (states, bindings, effects).
type GapSpec struct {
	Block module.Block
}

// gapKeys are the block keys a GapSpec mapping takes.
var gapKeys = []string{"format", "fg", "bg", "bold", "dim", "italic", "underline", "blink", "reverse", "strikethrough"}

// TextGap is a plain gap of s, mostly for tests.
func TextGap(s string) GapSpec {
	return GapSpec{Block: module.Block{Format: module.MustFormat(s)}}
}

// Empty reports whether the gap draws nothing.
func (g GapSpec) Empty() bool {
	return g.Block.Format == nil || g.Block.Format.String() == ""
}

func (g *GapSpec) UnmarshalYAML(n ast.Node) error {
	*g = GapSpec{}
	switch {
	case yamlx.IsNull(n):
		return nil
	case yamlx.IsScalar(n):
		f, err := module.CompileFormat(yamlx.Text(n))
		if err != nil {
			return err
		}
		g.Block.Format = f
	case yamlx.IsMap(n):
		for k := range yamlx.Pairs(n) {
			if !contains(gapKeys, yamlx.Text(k)) {
				msg := fmt.Sprintf("unknown key %q", yamlx.Text(k))
				if hint := didYouMean(yamlx.Text(k), gapKeys); hint != "" {
					msg += ", " + hint
				}
				return fmt.Errorf("%s; a gap takes a format and style keys, a `gap` entry takes the rest", msg)
			}
		}
		if err := yamlx.Decode(n, &g.Block); err != nil {
			return err
		}
	default:
		return fmt.Errorf("a gap must be text or a mapping of format and style keys")
	}
	if g.Block.Format != nil && len(g.Block.Format.Placeholders()) > 0 {
		return fmt.Errorf("a gap has no placeholders, got %v", g.Block.Format.Placeholders())
	}
	return nil
}

// GapPiece is one run of a rendered gap.
type GapPiece struct {
	Text  string
	Style vaxis.Style
}

// Pieces renders the gap over base, the styling it inherits.
func (g GapSpec) Pieces(base module.Block, vars map[string]string) []GapPiece {
	if g.Empty() {
		return nil
	}
	style := g.Block.Over(base).Style()
	parts, _ := g.Block.Format.RenderParts(0, nil)
	out := make([]GapPiece, 0, len(parts))
	for _, p := range parts {
		out = append(out, GapPiece{Text: p.Text, Style: p.Style.Apply(style, vars)})
	}
	return out
}
