// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package module

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/nekorg/pawbar/internal/lookup/colors"
	"go.rockorager.dev/vaxis"
)

// AttrMask tracks which text attributes a StyleDelta overrides.
type AttrMask uint8

const (
	DeltaBold AttrMask = 1 << iota
	DeltaDim
	DeltaItalic
	DeltaUnderline
	DeltaBlink
	DeltaReverse
	DeltaStrikethrough
)

// StyleDelta carries inline style overrides parsed from style tags or
// style() calls. zero fields inherit from the enclosing style.
type StyleDelta struct {
	Fg          string
	Bg          string
	AttrSet     AttrMask
	AttrVal     AttrMask
	TextSize    vaxis.TextSize
	HasTextSize bool
}

// IsZero reports whether no style field is overridden.
func (d StyleDelta) IsZero() bool { return d == StyleDelta{} }

// Over layers d on top of base so inner inline tags inherit outer ones.
func (d StyleDelta) Over(base StyleDelta) StyleDelta {
	out := base
	if d.Fg != "" {
		out.Fg = d.Fg
	}
	if d.Bg != "" {
		out.Bg = d.Bg
	}
	if d.AttrSet != 0 {
		out.AttrSet |= d.AttrSet
		out.AttrVal = (out.AttrVal &^ d.AttrSet) | (d.AttrVal & d.AttrSet)
	}
	if d.HasTextSize {
		out.TextSize = d.TextSize
		out.HasTextSize = true
	}
	return out
}

// Apply resolves d onto base using theme vars for @name tokens.
func (d StyleDelta) Apply(base vaxis.Style, vars map[string]string) vaxis.Style {
	if d.IsZero() {
		return base
	}
	out := base
	if d.Fg != "" {
		if c, ok := resolveStyleColor(d.Fg, vars); ok {
			out.Foreground = c
		}
	}
	if d.Bg != "" {
		if c, ok := resolveStyleColor(d.Bg, vars); ok {
			out.Background = c
		}
	}
	applyAttr := func(mask AttrMask, attr vaxis.AttributeMask) {
		if d.AttrSet&mask == 0 {
			return
		}
		if d.AttrVal&mask != 0 {
			out.Attribute |= attr
		} else {
			out.Attribute &^= attr
		}
	}
	applyAttr(DeltaBold, vaxis.AttrBold)
	applyAttr(DeltaDim, vaxis.AttrDim)
	applyAttr(DeltaItalic, vaxis.AttrItalic)
	applyAttr(DeltaBlink, vaxis.AttrBlink)
	applyAttr(DeltaReverse, vaxis.AttrReverse)
	applyAttr(DeltaStrikethrough, vaxis.AttrStrikethrough)
	if d.AttrSet&DeltaUnderline != 0 {
		if d.AttrVal&DeltaUnderline != 0 {
			out.UnderlineStyle = vaxis.UnderlineSingle
		} else {
			out.UnderlineStyle = vaxis.UnderlineOff
		}
	}
	return out
}

var styleVarRe = regexp.MustCompile(`^@[a-zA-Z][a-zA-Z0-9_-]*$`)

func isValidColorToken(tok string) bool {
	if tok == "" {
		return false
	}
	if strings.EqualFold(tok, "default") || styleVarRe.MatchString(tok) {
		return true
	}
	_, err := colors.ParseColor(tok)
	return err == nil
}

func resolveStyleColor(tok string, vars map[string]string) (vaxis.Color, bool) {
	cur := strings.TrimSpace(tok)
	for range 4 {
		if cur == "" {
			return 0, false
		}
		if strings.EqualFold(cur, "default") {
			return vaxis.Color(0), true
		}
		if nc, ok := neighborColor(cur); ok {
			return nc, true
		}
		if strings.HasPrefix(cur, "@") && len(vars) > 0 {
			if v, ok := vars[cur[1:]]; ok {
				cur = strings.TrimSpace(v)
				continue
			}
		}
		c, err := colors.ParseColor(cur)
		if err != nil {
			return 0, false
		}
		return c, true
	}
	return 0, false
}

// ParseStyleDelta parses space-separated Rich-style tokens:
//   - @var, #rrggbb, #rgb, named color, or default -> fg
//   - on <color> or bg:<color> -> bg
//   - fg:<color> -> fg
//   - bold/b, dim, italic/i, underline/u, blink, reverse, strike/strikethrough/s
//   - no<flag> or !<flag> clears that attribute
func ParseStyleDelta(spec string) (StyleDelta, error) {
	fields := strings.Fields(spec)
	if len(fields) == 0 {
		return StyleDelta{}, fmt.Errorf("empty style tag")
	}
	var d StyleDelta
	tsScale := 1
	tsWidth := 0
	tsNum, tsDen := 0, 0
	tsVA, tsHA := vaxis.VAlignTop, vaxis.HAlignLeft
	tsHasAlign := false
	setAttr := func(mask AttrMask, on bool) {
		d.AttrSet |= mask
		if on {
			d.AttrVal |= mask
		} else {
			d.AttrVal &^= mask
		}
	}
	for i := 0; i < len(fields); i++ {
		raw := fields[i]
		low := strings.ToLower(raw)
		switch low {
		case "on":
			if i+1 >= len(fields) {
				return StyleDelta{}, fmt.Errorf("style %q: 'on' requires a color", spec)
			}
			i++
			col := fields[i]
			if !isValidColorToken(col) {
				return StyleDelta{}, fmt.Errorf("style %q: invalid background color %q", spec, col)
			}
			d.Bg = col
		case "bold", "b":
			setAttr(DeltaBold, true)
		case "nobold", "!bold", "!b":
			setAttr(DeltaBold, false)
		case "dim":
			setAttr(DeltaDim, true)
		case "nodim", "!dim":
			setAttr(DeltaDim, false)
		case "italic", "i":
			setAttr(DeltaItalic, true)
		case "noitalic", "!italic", "!i":
			setAttr(DeltaItalic, false)
		case "underline", "u":
			setAttr(DeltaUnderline, true)
		case "nounderline", "!underline", "!u":
			setAttr(DeltaUnderline, false)
		case "blink":
			setAttr(DeltaBlink, true)
		case "noblink", "!blink":
			setAttr(DeltaBlink, false)
		case "reverse":
			setAttr(DeltaReverse, true)
		case "noreverse", "!reverse":
			setAttr(DeltaReverse, false)
		case "strike", "strikethrough", "s":
			setAttr(DeltaStrikethrough, true)
		case "nostrike", "nostrikethrough", "!strike", "!strikethrough", "!s":
			setAttr(DeltaStrikethrough, false)
		default:
			if strings.HasPrefix(low, "bg:") {
				col := raw[3:]
				if !isValidColorToken(col) {
					return StyleDelta{}, fmt.Errorf("style %q: invalid background color %q", spec, col)
				}
				d.Bg = col
				continue
			}
			if strings.HasPrefix(low, "fg:") {
				col := raw[3:]
				if !isValidColorToken(col) {
					return StyleDelta{}, fmt.Errorf("style %q: invalid foreground color %q", spec, col)
				}
				d.Fg = col
				continue
			}
			if strings.HasPrefix(low, "size:") {
				n, den, err := parseFraction(low[5:])
				if err != nil {
					return StyleDelta{}, fmt.Errorf("style %q: %w", spec, err)
				}
				tsNum, tsDen = n, den
				d.HasTextSize = true
				continue
			}
			if strings.HasPrefix(low, "scale:") {
				ts, err := ParseTextSizeString(low)
				if err != nil {
					return StyleDelta{}, fmt.Errorf("style %q: %w", spec, err)
				}
				tsScale = ts.Scale()
				d.HasTextSize = true
				continue
			}
			if strings.HasPrefix(low, "valign:") {
				v, err := parseTextVAlign(low[7:])
				if err != nil {
					return StyleDelta{}, fmt.Errorf("style %q: %w", spec, err)
				}
				tsVA, tsHasAlign, d.HasTextSize = v, true, true
				continue
			}
			if strings.HasPrefix(low, "halign:") {
				h, err := parseTextHAlign(low[7:])
				if err != nil {
					return StyleDelta{}, fmt.Errorf("style %q: %w", spec, err)
				}
				tsHA, tsHasAlign, d.HasTextSize = h, true, true
				continue
			}
			if isValidColorToken(raw) {
				d.Fg = raw
				continue
			}
			return StyleDelta{}, fmt.Errorf("style %q: unknown token %q", spec, raw)
		}
	}
	if d.HasTextSize {
		ts := vaxis.Scaled(tsScale, tsWidth)
		if tsNum > 0 && tsDen > tsNum {
			ts = ts.Fraction(tsNum, tsDen)
		}
		if tsHasAlign {
			ts = ts.Align(tsVA, tsHA)
		}
		d.TextSize = ts
	}
	return d, nil
}
