// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
	"github.com/nekorg/pawbar/internal/yamlx"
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

func (p *PadSide) UnmarshalYAML(n ast.Node) error {
	if !yamlx.IsScalar(n) {
		return errors.New("padding value must be an integer or pixel string like \"6px\"")
	}
	if yamlx.IsNull(n) {
		*p = PadSide{}
		return nil
	}
	if yamlx.IsInt(n) {
		var v int
		if err := yamlx.Decode(n, &v); err != nil {
			return err
		}
		if v < 0 {
			return fmt.Errorf("padding cannot be negative, got %d", v)
		}
		*p = PadSide{Value: v}
		return nil
	}
	side, err := parsePadSide(yamlx.Text(n))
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

func (p *Padding) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Scalar, yamlx.Null:
		if yamlx.IsNull(n) {
			*p = Padding{}
			return nil
		}
		var side PadSide
		if err := yamlx.Decode(n, &side); err != nil {
			return err
		}
		p.Left, p.Right = side, side
		return nil
	case yamlx.Seq:
		if yamlx.Len(n) < 1 || yamlx.Len(n) > 2 {
			return fmt.Errorf("padding list must have 1 or 2 entries, got %d", yamlx.Len(n))
		}
		var l PadSide
		if err := yamlx.Decode(yamlx.Items(n)[0], &l); err != nil {
			return err
		}
		r := l
		if yamlx.Len(n) == 2 {
			if err := yamlx.Decode(yamlx.Items(n)[1], &r); err != nil {
				return err
			}
		}
		p.Left, p.Right = l, r
		return nil
	case yamlx.Map:
		var raw struct {
			Left  *PadSide `yaml:"left"`
			Right *PadSide `yaml:"right"`
			X     *PadSide `yaml:"x"`
		}
		// check unknown keys
		for key := range yamlx.Pairs(n) {
			k := yamlx.KeyText(key)
			if k != "left" && k != "right" && k != "x" {
				return fmt.Errorf("unknown padding key %q (valid: left, right, x)", k)
			}
		}
		if err := yamlx.Decode(n, &raw); err != nil {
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
		return errors.New("padding must be an integer, pixel string, [left, right] list, or {left, right} mapping")
	}
}
