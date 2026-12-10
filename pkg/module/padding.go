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

	"gopkg.in/yaml.v3"
)

// PadSide is one horizontal padding edge, in cells or logical pixels.
type PadSide struct {
	Value int
	Px    bool
}

func (p PadSide) IsZero() bool { return p.Value == 0 }

func parsePadSide(s string) (PadSide, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return PadSide{}, fmt.Errorf("empty padding value")
	}
	px := false
	if strings.HasSuffix(s, "px") {
		px = true
		s = strings.TrimSpace(strings.TrimSuffix(s, "px"))
	} else if strings.HasSuffix(s, "c") {
		s = strings.TrimSpace(strings.TrimSuffix(s, "c"))
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return PadSide{}, fmt.Errorf("invalid padding %q", s)
	}
	if v < 0 {
		return PadSide{}, fmt.Errorf("padding cannot be negative, got %d", v)
	}
	return PadSide{Value: v, Px: px}, nil
}

func (p *PadSide) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return &yaml.TypeError{Errors: []string{"padding value must be an integer or pixel string like \"6px\""}}
	}
	if n.Tag == "!!null" {
		*p = PadSide{}
		return nil
	}
	if n.Tag == "!!int" {
		var v int
		if err := n.Decode(&v); err != nil {
			return err
		}
		if v < 0 {
			return fmt.Errorf("padding cannot be negative, got %d", v)
		}
		*p = PadSide{Value: v}
		return nil
	}
	side, err := parsePadSide(n.Value)
	if err != nil {
		return err
	}
	*p = side
	return nil
}

// Padding adds horizontal breathing room around a module or region.
type Padding struct {
	Left  PadSide
	Right PadSide
}

func (p Padding) IsZero() bool { return p.Left.IsZero() && p.Right.IsZero() }

func (p *Padding) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			*p = Padding{}
			return nil
		}
		var side PadSide
		if err := n.Decode(&side); err != nil {
			return err
		}
		p.Left, p.Right = side, side
		return nil
	case yaml.SequenceNode:
		if len(n.Content) < 1 || len(n.Content) > 2 {
			return fmt.Errorf("padding list must have 1 or 2 entries, got %d", len(n.Content))
		}
		var l PadSide
		if err := n.Content[0].Decode(&l); err != nil {
			return err
		}
		r := l
		if len(n.Content) == 2 {
			if err := n.Content[1].Decode(&r); err != nil {
				return err
			}
		}
		p.Left, p.Right = l, r
		return nil
	case yaml.MappingNode:
		var raw struct {
			Left  *PadSide `yaml:"left"`
			Right *PadSide `yaml:"right"`
			X     *PadSide `yaml:"x"`
		}
		// check unknown keys
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if k != "left" && k != "right" && k != "x" {
				return fmt.Errorf("unknown padding key %q (valid: left, right, x)", k)
			}
		}
		if err := n.Decode(&raw); err != nil {
			return err
		}
		if raw.X != nil {
			p.Left, p.Right = *raw.X, *raw.X
		}
		if raw.Left != nil {
			p.Left = *raw.Left
		}
		if raw.Right != nil {
			p.Right = *raw.Right
		}
		return nil
	default:
		return &yaml.TypeError{Errors: []string{"padding must be an integer, pixel string, [left, right] list, or {left, right} mapping"}}
	}
}
