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

// Length is a distance in cells, or in logical pixels when Px is set.
// yaml: a bare number or "2c" is cells, "6px" is pixels.
type Length struct {
	Value int
	Px    bool
}

func (l Length) IsZero() bool { return l.Value == 0 }

// ParseLength reads "2", "2c" or "6px".
func ParseLength(s string) (Length, error) {
	s = strings.TrimSpace(s)
	px := false
	switch {
	case strings.HasSuffix(s, "px"):
		px, s = true, strings.TrimSpace(strings.TrimSuffix(s, "px"))
	case strings.HasSuffix(s, "c"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "c"))
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return Length{}, fmt.Errorf("invalid length %q: want cells (2, \"2c\") or pixels (\"6px\")", s)
	}
	return Length{Value: v, Px: px}, nil
}

func (l *Length) UnmarshalYAML(n ast.Node) error {
	if !yamlx.IsScalar(n) {
		return errors.New("a length is cells (2, \"2c\") or pixels (\"6px\")")
	}
	if yamlx.IsNull(n) {
		*l = Length{}
		return nil
	}
	if yamlx.IsInt(n) {
		var v int
		if err := yamlx.Decode(n, &v); err != nil {
			return err
		}
		*l = Length{Value: v}
		return nil
	}
	v, err := ParseLength(yamlx.Text(n))
	if err != nil {
		return err
	}
	*l = v
	return nil
}

// Width is a length or a share of the monitor. Zero is unset.
type Width struct {
	Length
	Percent int
}

func (w *Width) UnmarshalYAML(n ast.Node) error {
	*w = Width{}
	bad := errors.New("want cells (48), pixels (\"600px\") or a share of the monitor (\"50%\"), more than 0")
	if !yamlx.IsScalar(n) {
		return bad
	}
	if yamlx.IsNull(n) {
		return nil
	}
	if s, ok := strings.CutSuffix(strings.TrimSpace(yamlx.Text(n)), "%"); ok {
		v, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || v < 1 || v > 100 {
			return errors.New("a share of the monitor goes from \"1%\" to \"100%\"")
		}
		w.Percent = v
		return nil
	}
	if err := w.Length.UnmarshalYAML(n); err != nil || w.Value < 1 {
		return bad
	}
	return nil
}

// Box is a length per side, for padding and margin.
// yaml follows css: one value for every side, [vertical, horizontal],
// [top, horizontal, bottom], [top, right, bottom, left], or a mapping of
// top, right, bottom, left, x and y where a side beats its axis.
type Box struct {
	Top, Right, Bottom, Left Length
}

func (b Box) IsZero() bool {
	return b.Top.IsZero() && b.Right.IsZero() && b.Bottom.IsZero() && b.Left.IsZero()
}

// negative reports whether any side is below zero.
func (b Box) Negative() bool {
	return b.Top.Value < 0 || b.Right.Value < 0 || b.Bottom.Value < 0 || b.Left.Value < 0
}

const boxForms = "one length, [vertical, horizontal], [top, horizontal, bottom], [top, right, bottom, left], or {top, right, bottom, left, x, y}"

func (b *Box) UnmarshalYAML(n ast.Node) error {
	switch yamlx.KindOf(n) {
	case yamlx.Null:
		*b = Box{}
		return nil
	case yamlx.Scalar:
		var l Length
		if err := yamlx.Decode(n, &l); err != nil {
			return err
		}
		*b = Box{l, l, l, l}
		return nil
	case yamlx.Seq:
		items := yamlx.Items(n)
		v := make([]Length, len(items))
		for i, it := range items {
			if err := yamlx.Decode(it, &v[i]); err != nil {
				return err
			}
		}
		switch len(v) {
		case 1:
			*b = Box{v[0], v[0], v[0], v[0]}
		case 2:
			*b = Box{v[0], v[1], v[0], v[1]}
		case 3:
			*b = Box{v[0], v[1], v[2], v[1]}
		case 4:
			*b = Box{v[0], v[1], v[2], v[3]}
		default:
			return fmt.Errorf("a list of %d values; want %s", len(v), boxForms)
		}
		return nil
	case yamlx.Map:
		for key := range yamlx.Pairs(n) {
			switch k := yamlx.KeyText(key); k {
			case "top", "right", "bottom", "left", "x", "y":
			default:
				return fmt.Errorf("unknown key %q (valid: top, right, bottom, left, x, y)", k)
			}
		}
		var raw struct {
			Top    *Length `yaml:"top"`
			Right  *Length `yaml:"right"`
			Bottom *Length `yaml:"bottom"`
			Left   *Length `yaml:"left"`
			X      *Length `yaml:"x"`
			Y      *Length `yaml:"y"`
		}
		if err := yamlx.Decode(n, &raw); err != nil {
			return err
		}
		*b = Box{}
		set := func(dst *Length, vals ...*Length) {
			for _, v := range vals {
				if v != nil {
					*dst = *v
				}
			}
		}
		set(&b.Top, raw.Y, raw.Top)
		set(&b.Bottom, raw.Y, raw.Bottom)
		set(&b.Left, raw.X, raw.Left)
		set(&b.Right, raw.X, raw.Right)
		return nil
	default:
		return fmt.Errorf("want %s", boxForms)
	}
}
